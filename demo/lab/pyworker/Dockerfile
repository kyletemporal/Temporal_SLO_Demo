FROM python:3.12-slim

# apt-get upgrade: the base tag lags Debian/Ubuntu security releases, so a
# fresh pull can still carry fixed-upstream CVEs (measured 2026-12-13: glibc,
# OpenSSL and zstd HIGHs in a current image). Trivy in CI fails the build on
# what this leaves behind.
RUN apt-get update && apt-get upgrade -y && rm -rf /var/lib/apt/lists/*

# One pinned dependency: the SDK under test.
# The hash-pinned lock, transitive packages included (audit M14). Re-lock with
# uv pip compile requirements.txt --universal --python-version 3.12 \
#   --generate-hashes --no-header -o requirements.lock
COPY requirements.lock /app/requirements.lock
RUN pip install --no-cache-dir --require-hashes --no-deps -r /app/requirements.lock && useradd -u 10001 app

COPY *.py /app/
WORKDIR /app
# Numeric, not the name: Kubernetes runAsNonRoot can only verify a numeric
# USER, and refuses to start a pod whose image names one (hadolint DL3066).
USER 10001
ENV PYTHONUNBUFFERED=1
ENTRYPOINT ["python", "worker.py"]
