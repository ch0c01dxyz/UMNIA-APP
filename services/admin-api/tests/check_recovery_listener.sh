#!/usr/bin/env bash
# Run only on the disposable native Admin CI runner after the systemd lock check.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test -f /etc/umnia/admin-state/restore.lock
test ! -e /etc/umnia/admin-state.case
test ! -e /etc/umnia/admin-recovery
test ! -e /etc/umnia/admin-state.transition
sudo install -m 0600 /dev/null /etc/umnia/admin-state.transition
# A restore failure must keep Admin closed. A competing transition cannot
# acquire the stable lock until the foreground restore command exits.
if sudo sh deploy/linux/with-admin-restore-lock.sh /bin/false; then exit 1; fi
test -f /etc/umnia/admin-state/restore.running
test ! -e /etc/umnia/admin-state/restore.lock
previous_case=$(sudo cat /etc/umnia/admin-state.case)
sudo sh deploy/linux/with-admin-restore-lock.sh --retry-interrupted sh -ec '
  test -f /etc/umnia/admin-state/restore.running
  if flock -nx /etc/umnia/admin-state.transition true; then exit 1; fi'
test -f /etc/umnia/admin-state/restore.lock
test "$(sudo cat /etc/umnia/admin-state.case)" != "$previous_case"
sudo useradd --system --user-group --no-create-home --shell /usr/sbin/nologin umnia_admin_redeemer
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d umnia_admin -c 'ALTER ROLE umnia_admin_redeemer LOGIN'
sudo install -d -m 0750 -g umnia_admin_redeemer /etc/umnia/admin-recovery
sudo chown root:umnia_admin_redeemer /etc/umnia/admin-state.case
sudo chmod 0640 /etc/umnia/admin-state.case
sudo useradd --system --no-create-home --shell /usr/sbin/nologin umnia_recover_ci
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d umnia_admin -c 'CREATE ROLE umnia_recover_ci LOGIN; GRANT umnia_admin_recovery TO umnia_recover_ci'
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=rootumnia.localhost' \
  -addext 'subjectAltName=DNS:rootumnia.localhost' -keyout "$RUNNER_TEMP/recovery.key" \
  -out "$RUNNER_TEMP/recovery.crt" >/dev/null 2>&1
sudo install -m 0640 -g umnia_admin_redeemer "$RUNNER_TEMP/recovery.key" /etc/umnia/admin-recovery/tls.key
sudo install -m 0644 "$RUNNER_TEMP/recovery.crt" /etc/umnia/admin-recovery/tls.crt
(cd services/admin-api && go build -o "$RUNNER_TEMP/admin-recovery-server" ./cmd/admin-recovery-server)
sudo install -m 0755 "$RUNNER_TEMP/admin-recovery-server" /usr/local/sbin/admin-recovery-server
sudo systemd-run --unit=umnia-test-recovery --property=User=umnia_admin_redeemer /usr/local/sbin/admin-recovery-server
trap 'sudo systemctl stop umnia-test-recovery' EXIT
curl --noproxy '*' --resolve rootumnia.localhost:8443:127.0.0.1 --cacert "$RUNNER_TEMP/recovery.crt" \
  --retry-connrefused --retry 10 --retry-delay 1 -fsS https://rootumnia.localhost:8443/ >/dev/null
RECOVERY_TEST_CERT="$RUNNER_TEMP/recovery.crt" node apps/web/tests/admin-recovery-browser.mjs
