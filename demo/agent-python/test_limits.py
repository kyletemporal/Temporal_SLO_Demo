"""Every rejection in limits.py, plus the cases that must still pass.

Runs on a bare python3 (no LangChain, no Temporal):

    python3 test_limits.py      # or: pytest test_limits.py

Wired into ``make agent-py-test``.
"""

from __future__ import annotations

import os
import sys

import limits
from limits import LimitError, check_request

PRICED = {"claude-opus-5", "mock-1"}


def call(**overrides):
    args = dict(
        prompt="Where is order-42?",
        provider="anthropic",
        model="",
        max_iterations=0,
        fail_tool_rate=0.0,
        priced=PRICED,
        default_model="claude-opus-5",
    )
    args.update(overrides)
    return check_request(**args)


REJECTED = [
    ("prompt over 8000 bytes", dict(prompt="x" * (limits.MAX_PROMPT_BYTES + 1)), {}),
    # Multi-byte: 2700 x 3-byte runes is 8100 bytes but only 2700 characters.
    ("prompt over the cap in bytes, not characters", dict(prompt="€" * 2700), {}),
    ("max_iterations 13", dict(max_iterations=13), {}),
    ("max_iterations one million", dict(max_iterations=1_000_000), {}),
    ("max_iterations negative", dict(max_iterations=-1), {}),
    ("unknown provider", dict(provider="not-a-provider"), {}),
    ("unpriced model", dict(model="some-model-nobody-priced"), {}),
    ("fail_tool_rate above 1", dict(fail_tool_rate=1.5), {"CHAOS_ENABLED": "1"}),
    ("fail_tool_rate with chaos off", dict(fail_tool_rate=0.4), {"CHAOS_ENABLED": ""}),
]

ACCEPTED = [
    ("defaults", dict(), {}, 8),
    ("max_iterations 12", dict(max_iterations=12), {}, 12),
    ("prompt of exactly 8000 bytes", dict(prompt="x" * limits.MAX_PROMPT_BYTES), {}, 8),
    ("fail_tool_rate with chaos on", dict(fail_tool_rate=0.4), {"CHAOS_ENABLED": "1"}, 8),
    ("model from AGENT_ALLOWED_MODELS", dict(provider="openai", model="gpt-4.1-mini"),
     {"AGENT_ALLOWED_MODELS": "gpt-4.1-mini, "}, 8),
    ("the Worker's own OPENAI_MODEL default", dict(provider="openai", default_model="gpt-4.1-mini"),
     {"OPENAI_MODEL": "gpt-4.1-mini"}, 8),
]

ENV_KEYS = ("CHAOS_ENABLED", "AGENT_ALLOWED_MODELS", "ANTHROPIC_MODEL", "OPENAI_MODEL")


def with_env(env: dict[str, str]):
    saved = {k: os.environ.get(k) for k in ENV_KEYS}
    for k in ENV_KEYS:
        os.environ.pop(k, None)
    os.environ.update({k: v for k, v in env.items() if v})
    return saved


def restore(saved):
    for k, v in saved.items():
        if v is None:
            os.environ.pop(k, None)
        else:
            os.environ[k] = v


def test_rejected():
    for name, overrides, env in REJECTED:
        saved = with_env(env)
        try:
            try:
                call(**overrides)
            except LimitError as exc:
                # The prefix is what classify_error buckets as bad_request,
                # which is what makes the failure non-retryable and visible.
                assert str(exc).startswith("bad_request"), (name, str(exc))
            else:
                raise AssertionError(f"{name}: accepted, want LimitError")
        finally:
            restore(saved)


def test_accepted():
    for name, overrides, env, want_iter in ACCEPTED:
        saved = with_env(env)
        try:
            got = call(**overrides)
            assert got.max_iterations == want_iter, (name, got)
        finally:
            restore(saved)


def test_trailing_comma_does_not_allow_empty_model():
    saved = with_env({"AGENT_ALLOWED_MODELS": "a,,b,"})
    try:
        assert "" not in limits.allowed_models(set())
    finally:
        restore(saved)


if __name__ == "__main__":
    failures = 0
    for fn in (test_rejected, test_accepted, test_trailing_comma_does_not_allow_empty_model):
        try:
            fn()
            print(f"ok    {fn.__name__}")
        except AssertionError as exc:
            failures += 1
            print(f"FAIL  {fn.__name__}: {exc}")
    sys.exit(1 if failures else 0)
