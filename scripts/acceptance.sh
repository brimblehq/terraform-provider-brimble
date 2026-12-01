#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

: "${BRIMBLE_API_KEY:?Set BRIMBLE_API_KEY to a Full access key from the test workspace}"
: "${BRIMBLE_TEAM_ID:?Set BRIMBLE_TEAM_ID to the test workspace ID}"
export BRIMBLE_API_URL="${BRIMBLE_API_URL:-https://api.brimble.io/core}"

echo "Core:      $BRIMBLE_API_URL"
echo "Workspace: $BRIMBLE_TEAM_ID"
echo "Resources whose names start with acc- or accps- in this workspace are created and then deleted."
echo

if ! curl -fsS -o /dev/null \
  -H "x-brimble-key: $BRIMBLE_API_KEY" \
  -H "x-brimble-team: $BRIMBLE_TEAM_ID" \
  "$BRIMBLE_API_URL/v1/iac/access"; then
  echo "The key can't reach Core, or it doesn't have the iac.manage scope." >&2
  exit 1
fi

status=0
TF_ACC=1 go test ./internal/provider -run '^TestAcceptance' -count=1 -timeout 90m -v || status=$?

echo
echo "Cleaning up anything the tests left behind"
if ! go test ./internal/provider -sweep=brimble -count=1 -timeout 30m; then
  echo "Cleanup failed. Delete acc-* and accps-* resources in the workspace by hand." >&2
fi

if [ "$status" -eq 0 ]; then
  echo "Acceptance tests passed."
else
  echo "Acceptance tests failed (exit $status)." >&2
fi
exit "$status"
