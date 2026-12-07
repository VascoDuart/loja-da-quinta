#!/usr/bin/env bash
# Creates the database roles of a new environment on a Neon branch and stores
# their connection strings, without any password ever reaching the screen,
# the shell history or a file (#19).
#
#   scripts/neon-init-roles.sh --env production
#
# 1. asks for the owner's connection string (Neon console, branch, role
#    loja_owner, database loja, direct connection, "Copy"): paste it, it is
#    not echoed;
# 2. checks the branch is empty (no migrator/app/readonly roles, no loja
#    schema) and stops otherwise;
# 3. generates the three passwords with openssl and runs
#    infra/neon/init-roles.sql (psql from the postgres:17-alpine image);
# 4. stores, in the GitHub Environment given by --env:
#      PROD_MIGRATIONS_DATABASE_URL  (migrator, for deploy.yml)
#      PROD_BACKUP_DATABASE_URL      (readonly, for backup.yml)
#    and copies the app role's URL to the clipboard, for DATABASE_URL on Render.
#
# Needs gh (logged in), openssl and Docker. The readonly password is not kept
# anywhere else; reset it in the Neon console if DBeaver ever needs it.

set -euo pipefail

env_name=""
while [ $# -gt 0 ]; do
  case "$1" in
    --env) env_name="$2"; shift 2 ;;
    -h|--help) sed -n '2,22p' "$0"; exit 0 ;;
    *) echo "Unknown option: $1" >&2; exit 2 ;;
  esac
done
fail() { echo "error: $1" >&2; exit 1; }
[ "$env_name" = "production" ] || fail "--env production is the only environment this script sets up"
for tool in gh openssl docker; do command -v "$tool" > /dev/null || fail "$tool is not installed"; done
docker info > /dev/null 2>&1 || fail "Docker is not running"
command -v clip.exe > /dev/null || fail "clip.exe not found (run this in Git Bash on Windows)"

image=postgres:17-alpine
root=$(git rev-parse --show-toplevel)

read -rsp "Owner connection string (paste, not shown): " OWNER_URL
echo
OWNER_URL=$(printf '%s' "$OWNER_URL" | tr -d '[:space:]')
case "$OWNER_URL" in
  postgres://*|postgresql://*) ;;
  *) fail "that does not look like a postgres:// connection string" ;;
esac
case "$OWNER_URL" in
  *-pooler.*) fail "use the direct connection (host without -pooler)" ;;
esac
export OWNER_URL

psql_owner() { docker run --rm -i -e OWNER_URL -e MIGRATOR_PW -e APP_PW -e READONLY_PW "$image" psql "$OWNER_URL" "$@"; }

state=$(psql_owner -At -v ON_ERROR_STOP=1 -c "
  SELECT (SELECT count(*) FROM pg_roles WHERE rolname IN ('migrator', 'app', 'readonly'))
      || ' ' || (SELECT count(*) FROM pg_namespace WHERE nspname = 'loja')
      || ' ' || current_database()")
read -r roles schemas db <<< "$state"
[ "$db" = "loja" ] || fail "connected to database '$db'; choose database loja in the Neon console"
if [ "$roles" != "0" ] || [ "$schemas" != "0" ]; then
  fail "this branch already has $roles of the 3 roles and $schemas loja schema: it is not empty. Nothing was changed."
fi

MIGRATOR_PW=$(openssl rand -hex 32)
APP_PW=$(openssl rand -hex 32)
READONLY_PW=$(openssl rand -hex 32)
export MIGRATOR_PW APP_PW READONLY_PW

# The passwords go in through the environment (\getenv), never on a command line.
{
  printf '%s\n' '\getenv migrator_pw MIGRATOR_PW' '\getenv app_pw APP_PW' '\getenv readonly_pw READONLY_PW'
  cat "$root/infra/neon/init-roles.sql"
} | psql_owner -q -1 -v ON_ERROR_STOP=1 -f -
echo "Roles migrator, app and readonly created; schema loja owned by migrator."

# Same host, database and options as the owner's URL, another user.
url_for() {
  local user="$1" pw="$2"
  printf '%s' "$OWNER_URL" | sed -E "s#^(postgres(ql)?://)[^@]*@#\1${user}:${pw}@#"
}
url_for migrator "$MIGRATOR_PW" | gh secret set PROD_MIGRATIONS_DATABASE_URL --env "$env_name"
url_for readonly "$READONLY_PW" | gh secret set PROD_BACKUP_DATABASE_URL --env "$env_name"
url_for app "$APP_PW" | clip.exe
unset OWNER_URL MIGRATOR_PW APP_PW READONLY_PW

echo "Stored PROD_MIGRATIONS_DATABASE_URL and PROD_BACKUP_DATABASE_URL in Environment '$env_name'."
echo "The app role's URL is on the clipboard: paste it as DATABASE_URL on the Render production service."
