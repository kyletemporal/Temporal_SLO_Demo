"""Checks that need the image's dependencies (temporalio, LangChain).

Run in the image: `docker run --rm <agent-python image> python test_runtime.py`.
test_limits.py stays dependency-free; this file covers what cannot be.
"""
from __future__ import annotations

import asyncio
import contextvars
import os
import sys

import agent
import worker

failures = 0


def check(name: str, ok: bool) -> None:
    global failures
    print(("ok   " if ok else "FAIL ") + name)
    failures += 0 if ok else 1


def env(**kv):
    for k in ("TEMPORAL_API_KEY", "TEMPORAL_TLS", "TEMPORAL_TLS_CA", "TEMPORAL_TLS_CERT", "TEMPORAL_TLS_KEY"):
        os.environ.pop(k, None)
    os.environ.update(kv)


def raises(fn) -> bool:
    try:
        fn()
    except RuntimeError:
        return True
    return False


# --- M5: connect options -----------------------------------------------------
env()
check("no settings -> plaintext, no key", worker.connect_options() == {})
env(TEMPORAL_API_KEY="k")
o = worker.connect_options()
check("api key alone turns TLS on", "tls" in o and o.get("api_key") == "k")
env(TEMPORAL_API_KEY="k", TEMPORAL_TLS="false")
check("api key over plaintext is refused", raises(worker.connect_options))
env(TEMPORAL_TLS="maybe")
check("unparseable TEMPORAL_TLS is refused", raises(worker.connect_options))
env(TEMPORAL_TLS="true", TEMPORAL_TLS_CERT="/etc/hostname")
check("client cert without key is refused", raises(worker.connect_options))
env(TEMPORAL_TLS="true")
check("TLS without a key, system roots", "tls" in worker.connect_options() and "api_key" not in worker.connect_options())
env()


# --- L10: the failure rate is per run ----------------------------------------
async def run_with(rate: float, n: int) -> int:
    """Set this task's rate, then call a tool the way LangChain does (sync
    tool on an executor thread). Returns how many calls failed."""
    agent._fail_tool_rate.set(rate)
    failed = 0
    for _ in range(n):
        try:
            await agent.lookup_order.ainvoke({"order_id": "o-1"})
        except Exception:  # noqa: BLE001
            failed += 1
        await asyncio.sleep(0)
    return failed


async def isolation() -> tuple[int, int]:
    chaos, clean = await asyncio.gather(
        asyncio.create_task(run_with(1.0, 50), context=contextvars.copy_context()),
        asyncio.create_task(run_with(0.0, 50), context=contextvars.copy_context()),
    )
    return chaos, clean


chaos, clean = asyncio.run(isolation())
check(f"chaos run fails every call ({chaos}/50)", chaos == 50)
check(f"concurrent clean run is untouched ({clean}/50 failed)", clean == 0)

print(f"{failures} failure(s)")
sys.exit(1 if failures else 0)
