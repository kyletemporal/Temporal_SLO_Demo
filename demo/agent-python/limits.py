"""Input limits for the LangChain agent Activity.

The same limits as ``demo/app/limits.go``, enforced where the money is spent.
Nothing in front of this Activity validates its input: anyone who can reach the
Temporal Frontend can start ``LangChainAgentWorkflow`` with
``max_iterations=1_000_000``, an arbitrary model string and a 1 MB prompt, and
before this module each of those went straight to the provider.

Deliberately free of LangChain and Temporal imports, so ``test_limits.py`` runs
on a bare ``python3`` — most hosts do not have this Worker's dependencies, which
is why its image exists.
"""

from __future__ import annotations

import os
from dataclasses import dataclass

# Mirrors maxAgentIterations / maxPromptBytes in demo/app/limits.go. Change both.
MAX_ITERATIONS = 12
MAX_PROMPT_BYTES = 8000
DEFAULT_ITERATIONS = 8

PROVIDERS = {"anthropic", "openai"}


class LimitError(ValueError):
    """A request outside the limits. Message starts with ``bad_request`` so
    ``telemetry.classify_error`` buckets it the way Go does."""


@dataclass(frozen=True)
class Checked:
    provider: str
    model: str
    max_iterations: int
    fail_tool_rate: float


def chaos_enabled() -> bool:
    return os.getenv("CHAOS_ENABLED") == "1"


def allowed_models(priced: set[str]) -> set[str]:
    """Priced models, plus AGENT_ALLOWED_MODELS, plus this Worker's own
    configured defaults. An unpriced model costs $0 on the dashboard, so the
    allow-list also keeps spend visible. Same rule as allowedModels in Go."""
    allowed = set(priced)
    allowed.update(m.strip() for m in os.getenv("AGENT_ALLOWED_MODELS", "").split(",") if m.strip())
    for key in ("ANTHROPIC_MODEL", "OPENAI_MODEL"):
        if os.getenv(key):
            allowed.add(os.environ[key])
    return allowed


def check_request(
    *,
    prompt: str,
    provider: str,
    model: str,
    max_iterations: int,
    fail_tool_rate: float,
    priced: set[str],
    default_model: str,
) -> Checked:
    """Validate one request. Raises LimitError; never clamps silently — a run
    quietly cut to 12 iterations reports max_iterations and reads as a model
    that failed to converge."""
    if len(prompt.encode("utf-8")) > MAX_PROMPT_BYTES:
        raise LimitError(f"bad_request: prompt is over {MAX_PROMPT_BYTES} bytes")

    if max_iterations == 0:
        max_iterations = DEFAULT_ITERATIONS
    if not 1 <= max_iterations <= MAX_ITERATIONS:
        raise LimitError(f"bad_request: max_iterations must be 1..{MAX_ITERATIONS}")

    provider = provider or "anthropic"
    if provider not in PROVIDERS:
        raise LimitError(f"bad_request: unknown provider {provider!r}")

    model = model or default_model
    if model not in allowed_models(priced):
        # The name is NOT echoed into any metric label by the caller of this
        # function; see agent.py. One label per rejected string would mint one
        # series per request.
        raise LimitError(f"bad_request: model {model!r} is not allowed")

    if not 0.0 <= fail_tool_rate <= 1.0:
        raise LimitError("bad_request: fail_tool_rate must be 0..1")
    if fail_tool_rate > 0 and not chaos_enabled():
        raise LimitError("bad_request: fail_tool_rate is a chaos lever and CHAOS_ENABLED is not 1")

    return Checked(provider, model, max_iterations, fail_tool_rate)
