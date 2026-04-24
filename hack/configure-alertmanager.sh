#!/usr/bin/env bash
# Register the alertmanager adapter webhook in OpenShift's AlertManager.
# Adds a catch-all route that forwards all firing alerts to the adapter
# with continue:true so existing routes still fire.
#
# Usage: NAMESPACE=openshift-lightspeed bash hack/configure-alertmanager.sh
set -euo pipefail

NS="${NAMESPACE:-openshift-lightspeed}"
RECEIVER_NAME="lightspeed-webhook"
ADAPTER_URL="http://lightspeed-alertmanager-adapter.${NS}.svc:9095/api/v1/alerts"

echo "==> Reading current AlertManager config..."
EXISTING=$(oc get secret alertmanager-main -n openshift-monitoring \
  -o jsonpath='{.data.alertmanager\.yaml}' | base64 -d)

if echo "${EXISTING}" | grep -q "${RECEIVER_NAME}"; then
  echo "    AlertManager receiver '${RECEIVER_NAME}' already configured — nothing to do."
  exit 0
fi

echo "==> Adding lightspeed webhook receiver and catch-all route..."
python3 -c "
import yaml, sys

config = yaml.safe_load(sys.stdin.read())

config.setdefault('receivers', []).append({
    'name': '${RECEIVER_NAME}',
    'webhook_configs': [{
        'url': '${ADAPTER_URL}',
        'send_resolved': False,
    }],
})

routes = config.get('route', {}).setdefault('routes', [])
routes.insert(0, {
    'receiver': '${RECEIVER_NAME}',
    'continue': True,
    'group_by': ['alertname', 'namespace'],
    'group_wait': '10s',
    'group_interval': '30s',
    'repeat_interval': '5m',
})

yaml.dump(config, sys.stdout, default_flow_style=False)
" <<< "${EXISTING}" | oc create secret generic alertmanager-main \
  -n openshift-monitoring \
  --from-file=alertmanager.yaml=/dev/stdin \
  --dry-run=client -o yaml | oc apply -f -

echo "    AlertManager receiver configured."
echo "    Receiver: ${RECEIVER_NAME}"
echo "    URL:      ${ADAPTER_URL}"
echo "    Route:    catch-all (continue: true)"
