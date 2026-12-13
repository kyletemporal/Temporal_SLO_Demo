#!/usr/bin/env bash
#
# Make sure demo/.env holds the stack's credentials, generating any that are
# missing. Idempotent: an existing value is never replaced.
#
#   bash scripts/ensure-env.sh          # called by `make` and ./deploy.sh
#
# WHY THIS EXISTS. docker-compose.yml used to carry `admin`/`admin` and the
# Postgres password `temporal` as literals. SECURITY.md said they were
# "overridable via environment" — they were not: a literal ignores both the
# shell and .env, so the documented mitigation did nothing. The compose file now
# REQUIRES them (${VAR:?...}), and this script is what keeps `make up` working
# without anyone choosing a password by hand.
#
# Values are random, 32 hex characters from /dev/urandom (via openssl when
# present). They live only in demo/.env, which .gitignore excludes (D3).

set -euo pipefail

cd "$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

ENV_FILE=.env
touch "$ENV_FILE"
chmod 600 "$ENV_FILE"

rand() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 16
  else
    od -An -N16 -tx1 /dev/urandom | tr -d ' \n'
  fi
}

# Present AND non-empty. `KEY=` counts as missing: Compose treats an empty value
# as unset for ${VAR:?}, so leaving it would fail every compose command.
has() { grep -qE "^$1=.+" "$ENV_FILE"; }

generated=()
ensure() {
  local key=$1 value=$2
  if ! has "$key"; then
    # Drop an empty `KEY=` line first, or the file would carry both.
    if grep -qE "^$key=$" "$ENV_FILE"; then
      grep -vE "^$key=$" "$ENV_FILE" > "$ENV_FILE.tmp" && mv "$ENV_FILE.tmp" "$ENV_FILE"
      chmod 600 "$ENV_FILE"
    fi
    printf '%s=%s\n' "$key" "$value" >> "$ENV_FILE"
    generated+=("$key")
  fi
}

ensure POSTGRES_PASSWORD "$(rand)"
ensure GRAFANA_ADMIN_PASSWORD "$(rand)"

[ ${#generated[@]} -eq 0 ] && exit 0

echo "==> generated ${generated[*]} into demo/.env (read it there; it is gitignored)" >&2

# Postgres applies POSTGRES_PASSWORD only when it initialises an EMPTY data
# directory. A stack created before this change has `temporal` baked into its
# database, and Temporal would now present the new password and fail to
# connect, with nothing in the error pointing here.
for key in "${generated[@]}"; do
  if [ "$key" = POSTGRES_PASSWORD ] && docker inspect tobs-postgres >/dev/null 2>&1; then
    cat >&2 <<'EOF'
    NOTE  an existing tobs-postgres container was initialised with the OLD
          password. Run `make reset` (or ./deploy.sh --clean) once, or Temporal
          will fail to authenticate. That wipes the demo's data.
EOF
  fi
done
