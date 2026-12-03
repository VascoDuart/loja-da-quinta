#!/usr/bin/env bash
# Clears the IPs of the audit log older than 90 days (RNF-13, ADR-0017). It is
# what the audit-ip-cleanup.yml workflow runs, and it also runs by hand:
#
#   scripts/audit-ip-cleanup.sh                       # staging; asks for the token without echo
#   API_URL=http://localhost:8080 scripts/audit-ip-cleanup.sh
#
# The token comes from JOBS_TOKEN (in CI) or is asked in the terminal. It can
# run as often as wanted: a second call finds nothing to clear.
#
# CI logs are public: only the number of rows cleared is shown.

set -euo pipefail

API_URL="${API_URL:-https://loja-da-quinta-api-staging.onrender.com}"

fail() {
  echo "::error::$1" >&2
  exit 1
}

token="${JOBS_TOKEN:-}"
if [ -z "$token" ]; then
  [ -t 0 ] || fail "JOBS_TOKEN is missing."
  read -rsp "Jobs token (not shown): " token
  echo >&2
fi
token="$(printf '%s' "$token" | tr -d '[:space:]')"
[ -n "$token" ] || fail "JOBS_TOKEN is missing."

# The Render API sleeps: the first request may take a while to wake it up.
curl --fail --silent --show-error --max-time 90 --retry 5 --retry-delay 15 --retry-all-errors \
  "$API_URL/api/v1/healthz" > /dev/null || fail "The API does not answer."

body="$(mktemp)"
trap 'rm -f "$body"' EXIT

# The token goes through stdin: it never shows in the process list nor in the
# logs. --retry only repeats transient failures (429, 5xx, timeouts), and
# repeating is safe.
code="$(printf 'X-Job-Token: %s\n' "$token" |
  curl --silent --show-error --max-time 60 --retry 3 --retry-delay 20 \
    --request POST --header @- --output "$body" --write-out '%{http_code}' \
    "$API_URL/api/v1/jobs/audit-ip-cleanup")" || fail "The cleanup request failed."

[ "$code" = "200" ] || fail "The API answered $code."

cleared="$(grep -o '"cleared":[0-9]*' "$body" | cut -d ':' -f 2 || true)"
[ -n "$cleared" ] || fail "Unexpected answer from the API."
echo "Audit rows without IP now: $cleared"
