"""Environment settings for the Python lab Worker, validated at startup.

Kept free of temporalio imports so the checks run anywhere (test_labsettings.py).

Audit I4 (2026-12-13): CONTROLLER_URL went to urlopen as-is, and urlopen also
speaks file: and ftp:; LANE went unchecked into a raw HTTP request line, so a
newline in it could add headers. Both are operator-set, so this is a guard
against a bad deploy, not against a remote attacker.

Audit M5: the Worker could only dial plaintext. Temporal Cloud and any mTLS
cluster needed a code edit, which is how plaintext gets shipped to them.
"""

from __future__ import annotations

import ipaddress
import re
import sys
from dataclasses import dataclass
from urllib.parse import urlsplit

LANE_PATTERN = re.compile(r"[a-z0-9-]{1,32}")
_TRUE = {"1", "true", "yes", "on"}
_FALSE = {"0", "false", "no", "off"}


class SettingsError(ValueError):
    pass


@dataclass(frozen=True)
class Controller:
    base: str  # scheme://host:port, no trailing slash
    scheme: str
    host: str
    port: int


def parse_controller(url: str) -> Controller:
    parts = urlsplit(url)
    if parts.scheme not in ("http", "https"):
        raise SettingsError(f"CONTROLLER_URL must be http:// or https://, got {url!r}")
    if not parts.hostname:
        raise SettingsError(f"CONTROLLER_URL has no host: {url!r}")
    if parts.username or parts.password or parts.query or parts.fragment or parts.path not in ("", "/"):
        raise SettingsError(f"CONTROLLER_URL must be scheme://host[:port] only, got {url!r}")
    try:
        port = parts.port or (443 if parts.scheme == "https" else 80)
    except ValueError as e:  # port out of range or not a number
        raise SettingsError(f"CONTROLLER_URL port: {e}") from None
    host = parts.hostname
    netloc = f"[{host}]" if ":" in host else host
    return Controller(f"{parts.scheme}://{netloc}:{port}", parts.scheme, host, port)


def validate_lane(lane: str) -> str:
    if not LANE_PATTERN.fullmatch(lane):
        raise SettingsError(f"LANE must match {LANE_PATTERN.pattern}, got {lane!r}")
    return lane


def is_local_target(target: str) -> bool:
    """Loopback, or a single-label name such as temporal:7233 (a Compose or
    namespace-local service). Mirrors Main.isLocalTarget in the Java Worker."""
    host = target
    if host.startswith("["):
        host = host[1:host.find("]")] if "]" in host else ""
    elif host.count(":") == 1:
        host = host.rsplit(":", 1)[0]
    host = host.lower()
    if host == "localhost":
        return True
    try:
        return ipaddress.ip_address(host).is_loopback
    except ValueError:
        return bool(host) and "." not in host and ":" not in host


def temporal_connect_kwargs(env: dict[str, str]) -> dict:
    """Keyword arguments for Client.connect beyond target/namespace/runtime.

    TLS turns on by itself when an API key is set, and an API key over
    plaintext is refused outright: the key would cross the network in clear.
    """
    api_key = env.get("TEMPORAL_API_KEY", "")
    tls_env = env.get("TEMPORAL_TLS", "").strip().lower()
    if tls_env and tls_env not in _TRUE | _FALSE:
        raise SettingsError(f"TEMPORAL_TLS must be true or false, got {tls_env!r}")
    cert, key = env.get("TEMPORAL_TLS_CERT", ""), env.get("TEMPORAL_TLS_KEY", "")
    ca = env.get("TEMPORAL_TLS_CA", "")
    if bool(cert) != bool(key):
        raise SettingsError("set both TEMPORAL_TLS_CERT and TEMPORAL_TLS_KEY, or neither")
    if api_key and tls_env in _FALSE:
        raise SettingsError("TEMPORAL_API_KEY with TEMPORAL_TLS=false would send the key in plaintext")

    want_tls = bool(api_key or cert or ca) or tls_env in _TRUE
    if tls_env in _FALSE:
        want_tls = False
    if (cert or ca) and not want_tls:
        raise SettingsError("TEMPORAL_TLS_CERT/CA are set but TEMPORAL_TLS=false")

    kwargs: dict = {}
    if want_tls:
        if cert or ca:
            from temporalio.service import TLSConfig  # only when TLS files are configured

            def read(p: str) -> bytes | None:
                if not p:
                    return None
                with open(p, "rb") as f:
                    return f.read()

            kwargs["tls"] = TLSConfig(server_root_ca_cert=read(ca), client_cert=read(cert),
                                      client_private_key=read(key))
        else:
            kwargs["tls"] = True
    if api_key:
        kwargs["api_key"] = api_key
    return kwargs


def warn_if_plaintext(target: str, kwargs: dict) -> None:
    if "tls" not in kwargs and not is_local_target(target):
        print(f"WARNING: connecting to {target} in PLAINTEXT with no credentials. "
              "Set TEMPORAL_API_KEY, or TEMPORAL_TLS=true (and TEMPORAL_TLS_CERT/KEY for mTLS).",
              file=sys.stderr, flush=True)
