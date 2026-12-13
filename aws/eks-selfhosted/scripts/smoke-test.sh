#!/usr/bin/env bash
# Run smoke/smoke.py inside the cluster: start a Workflow, run an Activity on a
# worker in the same pod, and confirm the closed execution reaches visibility.
#
# Needs egress to PyPI (through the VPC's NAT gateway) to install the SDK.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"
NS="temporal"
# 1.38.0, not 1.34.0: the 1.32-1.34 wheels bundle the Rust zip crate 8.6.0
# (CRITICAL CVE-2026-115905; SECURITY.md P11). Same pin as the demo images.
SDK_VERSION="1.38.0"

kubectl -n "$NS" delete job temporal-smoke --ignore-not-found >/dev/null
kubectl -n "$NS" create configmap temporal-smoke --from-file="$ROOT/smoke/smoke.py" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null

kubectl -n "$NS" apply -f - >/dev/null <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: temporal-smoke
spec:
  backoffLimit: 0
  ttlSecondsAfterFinished: 3600
  template:
    spec:
      restartPolicy: Never
      # It installs code from PyPI at runtime next to the DB-password Secret,
      # so it gets nothing it does not need: no root, no service-account
      # token, no privilege escalation, no capabilities, a read-only root
      # filesystem. pip installs with --user into HOME=/tmp, an emptyDir.
      # Verified locally: uid 65534, read-only root, cap-drop ALL, tmpfs /tmp
      # -> "import ok 1.34.0".
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65534
        runAsGroup: 65534
        seccompProfile: { type: RuntimeDefault }
      containers:
        - name: smoke
          image: python:3.12-slim
          command: ["sh", "-c", "pip install --user --quiet --disable-pip-version-check temporalio==$SDK_VERSION && python /smoke/smoke.py"]
          env:
            - { name: TEMPORAL_ADDRESS, value: "temporal-frontend.$NS.svc:7233" }
            - { name: TEMPORAL_NAMESPACE, value: default }
            - { name: HOME, value: /tmp }
            - { name: PIP_NO_CACHE_DIR, value: "1" }
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities: { drop: ["ALL"] }
          resources:
            requests: { cpu: 100m, memory: 256Mi }
            limits: { memory: 1Gi }
          volumeMounts:
            - { name: smoke, mountPath: /smoke }
            - { name: tmp, mountPath: /tmp }
      volumes:
        - { name: smoke, configMap: { name: temporal-smoke } }
        - { name: tmp, emptyDir: { sizeLimit: 1Gi } }
EOF

echo "==> smoke test running (installs the Python SDK first; ~1 minute)"
set +e
kubectl -n "$NS" wait --for=condition=complete job/temporal-smoke --timeout=5m >/dev/null 2>&1
ok=$?
set -e
kubectl -n "$NS" logs job/temporal-smoke
if [ $ok -ne 0 ]; then
  echo "SMOKE TEST FAILED" >&2
  exit 1
fi
