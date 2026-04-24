#!/usr/bin/env bash
# Fire a simulated AlertManager webhook to test the adapter.
#
# Usage: bash hack/fire-alert.sh [NAMESPACE]
set -euo pipefail

NS="${1:-openshift-lightspeed}"
ADAPTER_SVC="lightspeed-alertmanager-adapter"
PORT=9095

echo "==> Port-forwarding to ${ADAPTER_SVC}..."
oc port-forward -n "${NS}" "svc/${ADAPTER_SVC}" "${PORT}:${PORT}" &
PF_PID=$!
trap "kill ${PF_PID} 2>/dev/null" EXIT
sleep 2

echo "==> Firing test alert..."
HTTP_CODE=$(curl -s -o /dev/stderr -w "%{http_code}" \
  -X POST "http://localhost:${PORT}/api/v1/alerts" \
  -H "Content-Type: application/json" \
  -d '{
  "status": "firing",
  "alerts": [
    {
      "status": "firing",
      "labels": {
        "alertname": "KubePodCrashLooping",
        "namespace": "lightspeed-demo",
        "pod": "demo-app-xyz",
        "container": "app",
        "severity": "warning"
      },
      "annotations": {
        "description": "Pod lightspeed-demo/demo-app-xyz (app) is in CrashLoopBackOff and has restarted 5 times in the last 5 minutes.",
        "summary": "Pod is crash-looping.",
        "runbook_url": "https://runbooks.prometheus-operator.dev/runbooks/kubernetes/kubepodcrashlooping"
      },
      "startsAt": "2026-01-01T00:00:00Z",
      "fingerprint": "test-fingerprint-001"
    }
  ]
}')

echo ""
if [ "${HTTP_CODE}" = "200" ]; then
  echo "==> Alert sent successfully (HTTP ${HTTP_CODE})"
else
  echo "==> Alert failed (HTTP ${HTTP_CODE})"
  exit 1
fi

echo "==> Checking proposals..."
sleep 2
oc get lightspeedproposals -n "${NS}" -l ols.openshift.io/source=alertmanager
