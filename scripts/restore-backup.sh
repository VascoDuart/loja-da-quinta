#!/usr/bin/env bash
# Restores a production backup (backup.yml) into a throwaway local PostgreSQL,
# to prove it can be decrypted and read (RNF-12: a tested restore every month).
#
#   scripts/restore-backup.sh --key ~/.age/loja-backup.key            # latest backup
#   scripts/restore-backup.sh --key ~/.age/loja-backup.key --run 123   # a given run
#   scripts/restore-backup.sh --key ... --keep                         # leave the container running
#
# Needs gh (logged in), age and Docker. The age private key never leaves this
# machine; the plain dump only exists in a temporary folder that is deleted at
# the end. It prints the tables and their row counts, which stay on this
# terminal (never paste them into an issue: they are production data).
#
# For a real disaster recovery into Neon see docs/architecture/devops.md,
# section "Backups".

set -euo pipefail

key="" run="" keep=0
while [ $# -gt 0 ]; do
  case "$1" in
    --key) key="$2"; shift 2 ;;
    --run) run="$2"; shift 2 ;;
    --keep) keep=1; shift ;;
    -h|--help) sed -n '2,15p' "$0"; exit 0 ;;
    *) echo "Unknown option: $1" >&2; exit 2 ;;
  esac
done

fail() { echo "error: $1" >&2; exit 1; }
[ -n "$key" ] || fail "--key <age identity file> is required"
[ -f "$key" ] || fail "no such key file: $key"
for tool in gh age docker; do command -v "$tool" > /dev/null || fail "$tool is not installed"; done
docker info > /dev/null 2>&1 || fail "Docker is not running"

image=postgres:17-alpine
name=loja-restore-check
repo=$(gh repo view --json nameWithOwner --jq .nameWithOwner)

if [ -z "$run" ]; then
  run=$(gh run list --repo "$repo" --workflow backup.yml --status success --limit 1 --json databaseId --jq '.[0].databaseId')
  [ -n "$run" ] || fail "no successful backup run found"
fi
echo "Backup run: $run ($(gh run view "$run" --repo "$repo" --json createdAt --jq .createdAt))"

work=$(mktemp -d)
cleanup() {
  rm -rf "$work"
  if [ "$keep" -eq 0 ]; then docker rm -f "$name" > /dev/null 2>&1 || true; fi
}
trap cleanup EXIT

gh run download "$run" --repo "$repo" --dir "$work/artifact"
encrypted=$(find "$work/artifact" -name '*.dump.age' | head -n 1)
[ -n "$encrypted" ] || fail "the run has no .dump.age artifact (expired after 30 days?)"

age --decrypt --identity "$key" --output "$work/loja.dump" "$encrypted"
echo "Decrypted: $(du -h "$work/loja.dump" | cut -f1)"

docker rm -f "$name" > /dev/null 2>&1 || true
# Local throwaway password, only reachable from this machine.
docker run -d --name "$name" -e POSTGRES_PASSWORD=restore-check-only -e POSTGRES_DB=loja \
  -p 127.0.0.1:55432:5432 "$image" > /dev/null
for _ in $(seq 1 30); do
  docker exec "$name" pg_isready -U postgres -d loja > /dev/null 2>&1 && break
  sleep 1
done

docker exec "$name" psql -U postgres -d loja -q -v ON_ERROR_STOP=1 \
  -c "CREATE ROLE migrator; CREATE ROLE app; CREATE ROLE readonly;"
docker cp "$work/loja.dump" "$name:/tmp/loja.dump"
docker exec "$name" pg_restore -U postgres --dbname=loja --no-owner --exit-on-error /tmp/loja.dump
docker exec "$name" rm /tmp/loja.dump

echo "Restored. Tables and row counts:"
docker exec "$name" psql -U postgres -d loja -At -F ' ' -c "
  SELECT c.relname,
         (xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM loja.%I', c.relname), false, true, '')))[1]::text
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = 'loja' AND c.relkind IN ('r', 'p') ORDER BY 1"
echo "Migration version: $(docker exec "$name" psql -U postgres -d loja -At -c 'SELECT max(version_id) FROM loja.goose_db_version')"

if [ "$keep" -eq 1 ]; then
  echo "Container $name kept: postgres://postgres:restore-check-only@127.0.0.1:55432/loja (docker rm -f $name when done)"
fi
