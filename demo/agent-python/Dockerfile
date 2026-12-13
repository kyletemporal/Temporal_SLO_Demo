# syntax=docker/dockerfile:1
#
# The LangChain worker is an OPTIONAL service. It is behind the `langchain`
# compose profile, so `make up` does not build it and the default demo needs
# neither this image nor an API key.
#
# That matters because this image is large — LangChain's dependency tree is
# several hundred megabytes — and paying that on every `make up` to run a path
# most people will not exercise is a bad trade. `make agent-langchain` opts in.

FROM python:3.12-slim AS base

# apt-get upgrade: the base tag lags Debian/Ubuntu security releases, so a
# fresh pull can still carry fixed-upstream CVEs (measured 2026-12-13: glibc,
# OpenSSL and zstd HIGHs in a current image). Trivy in CI fails the build on
# what this leaves behind.
RUN apt-get update && apt-get upgrade -y && rm -rf /var/lib/apt/lists/*

ENV PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1

WORKDIR /app

# Requirements first so the dependency layer caches independently of the source.
# Without this split every edit to agent.py re-resolves the whole LangChain tree.
#
# The LOCK file, not requirements.txt, and every hash required (audit M14).
# requirements.txt pins 8 direct packages; LangChain pulls ~50 more, which were
# resolved fresh at every build, so two builds a month apart could differ and a
# compromised release of any of them would install silently. --require-hashes
# also rejects anything not in the lock; --no-deps stops pip resolving past it.
# Re-lock: see the header of requirements.txt.
COPY requirements.lock .
RUN pip install --require-hashes --no-deps -r requirements.lock

# test_parity.py rides along deliberately. It is the only way to run the
# contract check on a host without the OTel Python packages installed — which
# is most hosts, since this image exists precisely so nobody has to install
# them. A few KB of pure-Python test in exchange for a check that can actually
# be run is the right trade.
COPY telemetry.py limits.py agent.py workflow.py worker.py test_parity.py test_limits.py test_runtime.py ./

# Non-root. SECURITY.md finding P4 applies to every service in this stack, and
# a new one should not arrive already in violation.
RUN useradd --create-home --uid 10001 agent && chown -R agent:agent /app
# Numeric, not the name: Kubernetes runAsNonRoot can only verify a numeric
# USER, and refuses to start a pod whose image names one (hadolint DL3066).
USER 10001

CMD ["python", "worker.py"]
