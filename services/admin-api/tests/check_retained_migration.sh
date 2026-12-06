#!/usr/bin/env bash
# Disposable Compose fixture only. Start with a new postgres-admin volume.
set -euo pipefail
bootstrap=(docker compose exec -T postgres-admin psql -X -Atq -v ON_ERROR_STOP=1 -U umnia_admin_bootstrap -d umnia_admin)
expect_rejection() {
  local output
  if output=$(docker compose run --rm migrate-admin 2>&1); then
    echo "migration unexpectedly accepted fixture: $1" >&2
    exit 1
  fi
  if ! grep -Fq "$1" <<<"$output"; then
    printf '%s\n' "$output" >&2
    exit 1
  fi
}

docker compose up -d --wait postgres-admin
"${bootstrap[@]}" -c 'CREATE ROLE umnia_admin_migrator NOLOGIN'
expect_rejection 'Unrecognized existing Admin migration role'
"${bootstrap[@]}" -c 'DROP ROLE umnia_admin_migrator'
"${bootstrap[@]}" -c 'CREATE ROLE ci_retained_reader NOLOGIN; GRANT CONNECT ON DATABASE umnia_admin TO ci_retained_reader'
expect_rejection 'Unexpected Admin database or schema privileges'
test "$("${bootstrap[@]}" -c "SELECT datdba::regrole FROM pg_database WHERE datname = current_database()")" = umnia_admin_bootstrap
test "$("${bootstrap[@]}" -c "SELECT to_regnamespace('admin_auth') IS NULL AND to_regrole('umnia_admin_migrator') IS NULL")" = t
"${bootstrap[@]}" -c 'REVOKE CONNECT ON DATABASE umnia_admin FROM ci_retained_reader; DROP ROLE ci_retained_reader'

docker compose run --rm migrate-admin
"${bootstrap[@]}" -c 'ALTER TABLE admin_auth.principals DROP CONSTRAINT principals_user_handle_key'
expect_rejection 'Admin authentication schema definition has changed'
"${bootstrap[@]}" -c 'ALTER TABLE admin_auth.principals ADD CONSTRAINT principals_user_handle_key UNIQUE (user_handle)'
docker compose run --rm migrate-admin

for target in 'admin_auth.enrollment_grants bind_issued_grant' 'admin_issuance.approvals revoke_on_approval'; do
  read -r relation trigger <<<"$target"
  "${bootstrap[@]}" -c "ALTER TABLE $relation DISABLE TRIGGER $trigger"
  expect_rejection 'Missing or disabled recovery redemption trigger'
  "${bootstrap[@]}" -c "ALTER TABLE $relation ENABLE TRIGGER $trigger"
done
"${bootstrap[@]}" -c 'ALTER TABLE admin_redemption.bindings DISABLE TRIGGER revoke_bound_credentials'
expect_rejection 'Missing or disabled recovery credential revocation trigger'
"${bootstrap[@]}" -c 'ALTER TABLE admin_redemption.bindings ENABLE TRIGGER revoke_bound_credentials'
docker compose run --rm migrate-admin
