#!/usr/bin/env bash
# Only for the fresh native installation on the disposable GitHub runner.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test -f /etc/umnia/admin-state/normal
test ! -e /etc/umnia/admin-state.transition
test ! -e /etc/umnia/admin-enrollment
role=umnia_admin_initial_redeemer
sudo useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$role"
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d umnia_admin -c "ALTER ROLE $role LOGIN"
sudo install -m 0640 -g "$role" /dev/null /etc/umnia/admin-state.transition
sudo install -d -m 0750 -g "$role" /etc/umnia/admin-enrollment
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=rootumnia.localhost' \
  -addext 'subjectAltName=DNS:rootumnia.localhost' -keyout "$RUNNER_TEMP/initial.key" \
  -out "$RUNNER_TEMP/initial.crt" >/dev/null 2>&1
sudo install -m 0640 -g "$role" "$RUNNER_TEMP/initial.key" /etc/umnia/admin-enrollment/tls.key
sudo install -m 0644 "$RUNNER_TEMP/initial.crt" /etc/umnia/admin-enrollment/tls.crt
(cd services/admin-api && go build -o "$RUNNER_TEMP/admin-recovery-server" ./cmd/admin-recovery-server)
sudo install -m 0755 "$RUNNER_TEMP/admin-recovery-server" /usr/local/sbin/admin-recovery-server
sudo systemd-run --unit=umnia-test-initial --property=User="$role" /usr/local/sbin/admin-recovery-server --initial-enrollment
trap 'sudo systemctl stop umnia-test-initial' EXIT
curl --noproxy '*' --resolve rootumnia.localhost:8443:127.0.0.1 --cacert "$RUNNER_TEMP/initial.crt" \
  --retry-connrefused --retry 10 --retry-delay 1 -fsS https://rootumnia.localhost:8443/ >/dev/null
node apps/web/tests/admin-initial-browser.mjs
