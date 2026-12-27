#!/usr/bin/env bash
set -euo pipefail

# Sync GenieACS VirtualParameters, Provisions, and Presets from repo to GenieACS NBI API.
NBI_URL="${GENIEACS_NBI_URL:-http://127.0.0.1:7557}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "Syncing GenieACS VirtualParameters, Provisions & Presets to ${NBI_URL}..."

if [ -d "${SCRIPT_DIR}/vparams" ]; then
  for vp_file in "${SCRIPT_DIR}/vparams"/*.js; do
    [ -e "$vp_file" ] || continue
    vp_name="$(basename "$vp_file" .js)"
    echo "  -> VirtualParameter: ${vp_name}"
    curl -fsS -X PUT -H "Content-Type: application/javascript" \
      --data-binary "@${vp_file}" \
      "${NBI_URL}/virtual_parameters/${vp_name}"
  done
fi

curl -fsS -X PUT -H "Content-Type: application/javascript" \
  --data-binary "@${SCRIPT_DIR}/inform.js" \
  "${NBI_URL}/provisions/inform"

curl -fsS -X PUT -H "Content-Type: application/javascript" \
  --data-binary "@${SCRIPT_DIR}/default.js" \
  "${NBI_URL}/provisions/default"

curl -fsS -X PUT -H "Content-Type: application/json" \
  -d '{"weight":0,"channel":"default","events":{"0 BOOTSTRAP":true,"1 BOOT":true},"precondition":"true","configurations":[{"type":"provision","name":"inform"}]}' \
  "${NBI_URL}/presets/inform"

curl -fsS -X PUT -H "Content-Type: application/json" \
  -d '{"weight":10,"channel":"telemetry","events":{"0 BOOTSTRAP":true,"1 BOOT":true,"2 PERIODIC":true},"precondition":"true","configurations":[{"type":"provision","name":"default"}]}' \
  "${NBI_URL}/presets/default"

echo "Done! Active provisions & virtual parameters:"
curl -fsS "${NBI_URL}/provisions" | head -c 400
echo ""
curl -fsS "${NBI_URL}/virtual_parameters" | head -c 400
echo ""
