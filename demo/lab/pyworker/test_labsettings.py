"""Checks for labsettings. No dependencies: python3 test_labsettings.py"""

from labsettings import (
    SettingsError,
    is_local_target,
    parse_controller,
    temporal_connect_kwargs,
    validate_lane,
)


def raises(fn, *a) -> bool:
    try:
        fn(*a)
    except SettingsError:
        return True
    return False


def main() -> None:
    fails = []

    def check(ok: bool, what: str) -> None:
        if not ok:
            fails.append(what)

    c = parse_controller("http://lab-controller:8095")
    check((c.base, c.host, c.port) == ("http://lab-controller:8095", "lab-controller", 8095), f"compose url {c}")
    check(parse_controller("https://lab.internal").port == 443, "https default port")
    check(parse_controller("http://[::1]:8095").base == "http://[::1]:8095", "ipv6 base")
    for bad in ["file:///etc/passwd", "ftp://x/", "lab-controller:8095", "http://", "http://u:p@h:1",
                "http://h:1/x", "http://h:1?q", "http://h:99999"]:
        check(raises(parse_controller, bad), f"CONTROLLER_URL {bad!r} accepted")

    for good in ["python", "py-2", "a" * 32]:
        check(validate_lane(good) == good, f"lane {good!r} refused")
    for bad in ["", "Python", "py\r\nX: 1", "a" * 33, "py thon", "py/../x"]:
        check(raises(validate_lane, bad), f"lane {bad!r} accepted")

    check(temporal_connect_kwargs({}) == {}, "plaintext default changed")
    check(temporal_connect_kwargs({"TEMPORAL_API_KEY": "k"}) == {"tls": True, "api_key": "k"}, "api key => tls")
    check(temporal_connect_kwargs({"TEMPORAL_TLS": "true"}) == {"tls": True}, "TEMPORAL_TLS=true")
    check(temporal_connect_kwargs({"TEMPORAL_TLS": "false"}) == {}, "TEMPORAL_TLS=false")
    check(raises(temporal_connect_kwargs, {"TEMPORAL_API_KEY": "k", "TEMPORAL_TLS": "false"}),
          "api key over plaintext accepted")
    check(raises(temporal_connect_kwargs, {"TEMPORAL_TLS_CERT": "/c"}), "cert without key accepted")
    check(raises(temporal_connect_kwargs, {"TEMPORAL_TLS": "maybe"}), "TEMPORAL_TLS=maybe accepted")

    for t in ["temporal:7233", "localhost:7233", "127.0.0.1:7233", "[::1]:7233"]:
        check(is_local_target(t), f"{t} not local")
    for t in ["temporal.example.com:7233", "10.0.0.5:7233", "[2001:db8::1]:7233", ""]:
        check(not is_local_target(t), f"{t} local")

    for f in fails:
        print("FAIL", f)
    print(f"{len(fails)} failure(s)")
    raise SystemExit(1 if fails else 0)


if __name__ == "__main__":
    main()
