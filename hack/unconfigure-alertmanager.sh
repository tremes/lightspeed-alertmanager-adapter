#!/usr/bin/env bash
# Remove the lightspeed webhook receiver and route from AlertManager config.
#
# Usage: bash hack/unconfigure-alertmanager.sh
set -euo pipefail

RECEIVER_NAME="lightspeed-webhook"

echo "==> Reading current AlertManager config..."
EXISTING=$(oc get secret alertmanager-main -n openshift-monitoring \
  -o jsonpath='{.data.alertmanager\.yaml}' | base64 -d)

if ! echo "${EXISTING}" | grep -q "${RECEIVER_NAME}"; then
  echo "    AlertManager receiver '${RECEIVER_NAME}' not found — nothing to do."
  exit 0
fi

echo "==> Removing lightspeed webhook receiver and route..."
python3 -c "
import yaml, sys

config = yaml.safe_load(sys.stdin.read())

config['receivers'] = [r for r in config.get('receivers', [])
                       if r.get('name') != '${RECEIVER_NAME}']

if 'route' in config and 'routes' in config['route']:
    config['route']['routes'] = [r for r in config['route']['routes']
                                  if r.get('receiver') != '${RECEIVER_NAME}']

yaml.dump(config, sys.stdout, default_flow_style=False)
" <<< "${EXISTING}" | oc create secret generic alertmanager-main \
  -n openshift-monitoring \
  --from-file=alertmanager.yaml=/dev/stdin \
  --dry-run=client -o yaml | oc apply -f -

echo "    AlertManager receiver removed."
