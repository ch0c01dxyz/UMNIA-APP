#!/usr/bin/env bash
# Only for the fresh native installation on the disposable GitHub runner.
set -euo pipefail
test "${GITHUB_ACTIONS:-}" = true
test -f /etc/umnia/admin-state/normal
test ! -e /etc/umnia/admin-state.transition
test ! -e /etc/umnia/admin-enrollment
test ! -e /etc/umnia/admin-signin
sudo groupadd --system umnia_admin_state_readers
sudo install -m 0640 -g umnia_admin_state_readers /dev/null /etc/umnia/admin-state.transition
for mode in initial signin; do
  if test "$mode" = initial; then
    role=umnia_admin_initial_redeemer
    dir=/etc/umnia/admin-enrollment
    flag=--initial-enrollment
  else
    role=umnia_admin_signin
    dir=/etc/umnia/admin-signin
    flag='--sign-in --account-recovery'
    sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d umnia_admin -c 'ALTER ROLE umnia_admin_account_redeemer LOGIN'
    ident=$(sudo -u postgres psql -XAtqc 'SHOW ident_file')
    hba=$(sudo -u postgres psql -XAtqc 'SHOW hba_file')
    echo 'umnia_case_listener umnia_admin_signin umnia_admin_account_redeemer' | sudo tee -a "$ident" >/dev/null
    sudo sed -i '1i local umnia_admin umnia_admin_account_redeemer peer map=umnia_case_listener' "$hba"
    sudo -u postgres psql -XAtqc 'SELECT pg_reload_conf()'
  fi
  sudo useradd --system --user-group --groups umnia_admin_state_readers --no-create-home --shell /usr/sbin/nologin "$role"
  sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d umnia_admin -c "ALTER ROLE $role LOGIN"
  sudo install -d -m 0750 -g "$role" "$dir"
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=rootumnia.localhost' \
    -addext 'subjectAltName=DNS:rootumnia.localhost' -keyout "$RUNNER_TEMP/$mode.key" \
    -out "$RUNNER_TEMP/$mode.crt" >/dev/null 2>&1
  sudo install -m 0640 -g "$role" "$RUNNER_TEMP/$mode.key" "$dir/tls.key"
  sudo install -m 0644 "$RUNNER_TEMP/$mode.crt" "$dir/tls.crt"
  printf '[Service]\nUser=%s\nExecStart=/usr/local/sbin/admin-recovery-server %s\n' "$role" "$flag" |
    sudo tee "/run/systemd/system/umnia-test-$mode.service" >/dev/null
done
sudo systemctl daemon-reload
(cd services/admin-api && go build -o "$RUNNER_TEMP/admin-recovery-server" ./cmd/admin-recovery-server)
sudo install -m 0755 "$RUNNER_TEMP/admin-recovery-server" /usr/local/sbin/admin-recovery-server
sudo systemctl start umnia-test-initial
trap 'sudo systemctl stop umnia-test-initial umnia-test-signin' EXIT
curl --noproxy '*' --resolve rootumnia.localhost:8443:127.0.0.1 --cacert "$RUNNER_TEMP/initial.crt" \
  --retry-connrefused --retry 10 --retry-delay 1 -fsS https://rootumnia.localhost:8443/ >/dev/null
node apps/web/tests/admin-initial-browser.mjs
