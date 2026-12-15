# Admin recovery on Linux (native PostgreSQL and systemd)

Work at the physical Linux console. The enrollment operator records pending staff before initial grant issuance. A different named recovery operator verifies identity, approves recovery and records its reason. Keep a case record outside database backups. Do not record enrollment codes, PINs, private keys or connection secrets.

The permanent Admin hostname and WebAuthn RP ID is `rootumnia.localhost`. Preserve it after restoring or replacing the host. Use a locally trusted TLS certificate covering that hostname. Physical key acceptance remains pending; virtual authenticators are used for browser testing.

## Verify the operator console

Build the [host command](../../services/admin-api/README.md#local-initial-enrollment) and run `./admin-enroll --check-console` from its directory at a foreground Linux text VT on the host. Keep remote viewing and recording off. Expect `Physical console check passed.` and exit code zero. If the check fails, stop the ceremony and verify the terminal and all three standard streams. This check can run with Admin stopped and the database offline. It does not issue a code or change the restore lock.

## Provision host state before first startup

Keep `/etc/umnia/admin-state` on persistent host storage outside database backups. On a verified new installation or a reviewed upgrade with known clean restore history, ensure `/etc/umnia` and its parents are root-owned and writable only by trusted administrators. From the physical console, initialize the directory once. The following command stops if the directory already exists. Preserve existing state on upgrades. If restore history is uncertain, keep Admin stopped.

~~~sh
sudo mkdir -m 0755 /etc/umnia/admin-state && sudo install -m 0644 /dev/null /etc/umnia/admin-state/normal
~~~

## Review a local Admin request

Apply migrations through 026 and use the matching host binary. In normal mode, an existing Admin opens **Admin dan operator → Pengajuan Admin baru** and enters the full name and local login for the single YubiKey profile. Only the requester may edit or cancel it. It expires after 24 hours. Edits replace the request ID without extending the deadline.

At the physical console, independently verify the staff identity, authorization for full Admin access, latest request UUID, exact name and login. Use the dedicated enrollment account. Replace the example values with verified values and quote each argument literally. Never execute a command supplied by a requester.

```bash
/usr/local/sbin/admin-enroll --from-request --operator umnia_enroll_ari --principal 8cd01b65-6379-4de1-8b15-a64467902ccf --label 'Example staff' --local-login example.staff --reason STAFF-123
```

Expect `Pending registration confirmed. No grant issued.` The request is consumed once. Refresh the directory and verify the pending account. On failure, check the pending account and current request before retrying. Never omit `--from-request` to retry a rejected request. The OS administrator still performs the separate issuance step below.

## Issue a first-enrollment code

Complete Admin migration 010. The enrollment operator registers the staff member with `admin-enroll`. The OS administrator checks the person's identity and pending UUID against the staff roster. Build `./cmd/admin-issue-enrollment` from `services/admin-api` and install it root-owned under `/usr/local/sbin`. Configure the root peer mapping described under [Issue the local recovery code](#issue-the-local-recovery-code). Provision the permanent transition file described under [Close Admin for a restore](#close-admin-for-a-restore) before first issuance.

With the host in normal mode, run the following at the elevated physical console, substituting the pending staff UUID. Keep the code on that console. Record the operator, staff UUID and outcome in the enrollment record.

~~~sh
/usr/local/sbin/admin-issue-enrollment --operator umnia_issue_ari --principal "$principal_id"
~~~

The code expires in ten minutes. If display is interrupted, verify the pending identity again and reissue to supersede the unused code. Redeem the code in the local browser as described below. Use the restore procedure for a disabled or previously enrolled identity.

## Redeem a first-enrollment code

Apply Admin migrations through 020. Keep the host in normal mode. Enable LOGIN for the migration-provisioned `umnia_admin_initial_redeemer` role. Provision its matching local service account and require PostgreSQL peer authentication on the Admin socket. Keep that role separate from the recovery listener and issuer logins. Give the initial-enrollment and sign-in service accounts read-only access to the permanent transition file through a dedicated group such as `umnia_admin_state_readers`. Set its owner to root, group to that reader group, and mode to `0640`. Grant the service read/traverse access to the state directory. Under `/etc/umnia/admin-enrollment`, install a locally trusted certificate as `tls.crt` and its private key as `tls.key`. Set the directory and key to `root:umnia_admin_initial_redeemer`, with modes `0750` and `0640`, respectively. Install the binary root-owned and run it under the dedicated service account.

~~~sh
sudo -u umnia_admin_initial_redeemer /usr/local/sbin/admin-recovery-server --initial-enrollment
~~~

### One YubiKey 4 and a local password

For a new account using this profile, include `--local-login NAME` in the physical-console enrollment command above. Use a unique lowercase login beginning with a letter. Give the account holder the login name. The holder sets the password in the local browser.

At `https://rootumnia.localhost:8443/`, exchange the enrollment code, select **Daftarkan YubiKey** and touch the key when prompted. Select **Verifikasi YubiKey** and touch it again. Enter a new local password and select **Simpan kata sandi**. Wait for **Akun Admin sudah aktif.** Switch to the sign-in listener. Sign in with the account name and password, then touch the registered key.

If this account loses its only key on a healthy host, follow [Recover a lost YubiKey for one account](#recover-a-lost-yubikey-for-one-account). For a database restore, complete host lockout and invalidation, register a fresh credential, set a new password and complete operator activation and reopening. An available YubiKey can generate a fresh credential after restore.

### Two-key enrollment

On the same host, visit `https://rootumnia.localhost:8443/`, enter the code in **Kode pendaftaran** and select **Tukar kode**. The tab can check the restricted enrollment session for up to ten minutes. Closing or refreshing the tab loses the session handle. Connect the primary device and select **Daftarkan kunci utama**. Remove it and use a different device for **Daftarkan kunci cadangan**. Reconnect the primary for **Verifikasi kunci utama**, then the spare for **Verifikasi kunci cadangan**. Complete each device's user verification prompt. After both proofs, select **Aktifkan akun Admin**. Wait for **Akun Admin sudah aktif.** Activation makes both verified credentials available for this account and ends the enrollment session. Stop the enrollment listener and switch to the sign-in listener for everyday use.

If the activation response is interrupted, keep the tab open and select **Aktifkan akun Admin** again before the original enrollment session expires. If the tab is gone or confirmation expires, have the local database administrator check the principal's current status and authorization version against the successful `initial_principal_activated` audit event for that staff UUID before restarting enrollment. If activation has not occurred and the identity is still pending, verify the person again and issue a fresh code. This revokes the previous enrollment session and retires its staged keys. Repeat both registrations and proofs with fresh device-generated key pairs. Stop this listener before starting a restore.

## Sign in to the local Admin account

Apply Admin migrations through 020; `configure-postgres.sh` applies every file in `services/admin-api/migrations`, including 017 and 018. The staff account must be active, the host marker must be `normal`, and the other browser listeners must be stopped before starting sign-in on the same loopback port.

Provision a dedicated service account named `umnia_admin_signin` with its own primary group. Grant it membership in the state-reader group for the read-only transition lock. Verify read/traverse access to the normal marker and state directory. Enable LOGIN on the matching migration-provisioned database role and require local PostgreSQL peer authentication as the matching OS user. Keep the account outside all enrollment, recovery and issuer credential groups.

Install the locally trusted certificate as `/etc/umnia/admin-signin/tls.crt` and its private key as `tls.key`. Set the directory and key to owner/group `root:umnia_admin_signin` and modes `0750` and `0640` respectively. Run the root-owned host executable under the dedicated service account.

~~~sh
sudo -u umnia_admin_signin /usr/local/sbin/admin-recovery-server --sign-in
~~~

Open `https://rootumnia.localhost:8443/` on the host, connect either enrolled device and select **Masuk dengan kunci keamanan**. Complete the device's local verification and check the displayed staff identity. Select **Keluar** when finished. Sessions expire after 15 minutes of inactivity or eight hours from sign-in. Stop the sign-in listener before starting restore or enrollment.

### Recover a lost YubiKey for one account

Before the incident, apply the targeted key-loss migration and install the root-owned `admin-issue-key-loss` binary built from `./cmd/admin-issue-key-loss` under `/usr/local/sbin`. Use the existing root peer mapping for the independent issuer. Enable LOGIN for the dedicated database role `umnia_admin_account_redeemer`. Add these entries before broader authentication rules and reload PostgreSQL:

~~~text
# pg_ident.conf
umnia_account_recovery  umnia_admin_signin  umnia_admin_account_redeemer
# pg_hba.conf
local  umnia_admin  umnia_admin_account_redeemer                  peer map=umnia_account_recovery
local  all          umnia_admin_account_redeemer                  reject
host   all          umnia_admin_account_redeemer  0.0.0.0/0      reject
host   all          umnia_admin_account_redeemer  ::/0           reject
~~~

Start the normal loopback service with the existing sign-in TLS and state permissions:

~~~sh
sudo -u umnia_admin_signin /usr/local/sbin/admin-recovery-server --sign-in --account-recovery
~~~

The recovery operator signs in at the host under the matching OS account:

~~~sh
psql -X -h /var/run/postgresql -U umnia_recover_ari -d umnia_admin -v ON_ERROR_STOP=1
~~~

At the physical console, verify the account holder against the staff roster. Confirm the UUID of the active password-and-YubiKey account. Record the reason and a new lowercase case UUID in the external incident record. Approval immediately disables the target account and revokes its password, registered key, sessions and grants. Other accounts retain their access and the host gate stays normal. The operator records that approval with:

~~~sql
\prompt 'Key-loss case UUID: ' loss_case
\prompt 'Verified Admin principal UUID: ' principal
SELECT admin_recovery.approve_password_key_loss(:'loss_case'::uuid, :'principal'::uuid);
\q
~~~

Give the case and principal UUIDs to the issuing OS administrator. Within ten minutes, that administrator enters the same identifiers at the elevated physical console and runs:

~~~sh
read -r -p 'Key-loss case UUID: ' loss_case
read -r -p 'Admin principal UUID: ' principal_id
/usr/local/sbin/admin-issue-key-loss --operator umnia_issue_ari --case "$loss_case" --principal "$principal_id"
~~~

The issuer displays the full one-time code at the local console. It expires ten minutes after issuance. At `https://rootumnia.localhost:8443/recover-account/`, the account holder enters the code, registers a compatible replacement key, touches it again to prove possession and sets a new local password. Complete this session within ten minutes of redemption. Sign in through the normal Admin page with the existing account name, new password and replacement key. Record the case, named operators and outcome. Keep the code and password out of screenshots and incident records.

If code issuance, display or redemption is uncertain, check the account state first. While recovery is pending, the operator can approve the same case again. This invalidates earlier codes and browser sessions and starts a fresh approval window. Successful activation closes the case. If the only key is still missing and a compatible replacement is unavailable, the account stays disabled.

### Revoke one lost key

Sign in at `https://rootumnia.localhost:8443/` with the key you still have. If you already have a session and are unsure which key opened it, sign out and sign in again with that key. Select **Laporkan kunci hilang**. Read the confirmation: the key used for this session will stay active; the other key will be revoked and all your Admin sessions will end.

Select **Cabut kunci lain dan akhiri semua sesi** and complete the fresh verification on the same security key. **Batal** closes the confirmation before verification. After success, sign in again using the key you kept, then [register a replacement key](#register-a-replacement-key). If both keys are missing, follow the separate identity recovery procedure below.

### Register a replacement key

Use this after [Revoke one lost key](#revoke-one-lost-key), when the key used for your session is your only active key. Have the kept key and a new security key ready. The new key must be a physically separate device. Confirm this yourself: a different credential ID does not prove that two keys are separate devices.

1. Sign in with the kept key. Under **Tambah kunci pengganti**, select **Mulai tambah kunci pengganti**.
2. Verify the kept key when the browser asks.
3. Register the new key.
4. Verify the new key.

Each step's challenge expires after five minutes or when the session ends. At most five attempts may start per minute. On success, all your Admin sessions end. Sign in again with either key and store the keys separately. If the page says a replacement can be added only when your session key is your sole active key, revoke the lost key first or reload the page and sign in again. The same message appears after five attempts within a minute; wait one minute, then try again. If the page cannot confirm the result, reload it to check whether the new key is active.

A failed or abandoned attempt can leave the new key pending and unusable. Start again; starting a new attempt revokes the pending key; until then it cannot sign in. While the restore gate is closed, replacement requests return 503. Each step checks the restore gate after the database change, so a step can complete and still return 503; reload the page to check whether the new key is active. The audit log records `admin_key_replacement_registered`, `admin_key_replacement_verified`, `admin_key_replacement_abandoned` and failed `admin_key_replacement_proof` events without secrets. Physical FIDO2 acceptance remains pending; browser tests use virtual authenticators.

## Select the incident

| Event | Operator action |
| --- | --- |
| One of two keys lost | Follow [Revoke one lost key](#revoke-one-lost-key), then [Register a replacement key](#register-a-replacement-key). The affected Admin authorizes both changes by verifying the key they kept. |
| Both keys lost | Have the separate recovery operator verify the staff member locally and authorize suspension and two-key re-enrollment. Never substitute a new account or an initial grant for recovery of the existing identity. |
| Any UMNIA database restored | Close Admin before the restore, invalidate all earlier Admin access and require fresh credentials for each returning administrator according to the account profile. This also applies to a Business-only restore. |
| Database outage or service restart | Diagnose service readiness. Key rotation is required when a restore occurs. |

## Close Admin for a restore

1. Provision the permanent transition file once in the protected host directory, as root, before enabling reopening. Use `sudo sh -ec 'umask 077; set -C; : > /etc/umnia/admin-state.transition'` for first creation. Verify a regular root-owned file with mode 0600, or 0640 with the dedicated state-reader group. Preserve the same file across upgrades and exclude it from backups. Restore and reopening lock this file for the duration of each transition.

2. Suspend all automatic Admin startup, stop all Admin browser listeners and disable the normal service. Verify that the service is inactive and disabled. Keep the public Business service separate.

   ~~~sh
   sudo systemctl disable --now umnia-admin-api.service
   systemctl show umnia-admin-api.service -p ActiveState -p UnitFileState
   ~~~

3. From the trusted deployment checkout, set `restore_script` to the absolute path of the approved foreground restore command for this backup. The command must wait for completion and return a failing exit code on error.

   ~~~sh
   sudo sh deploy/linux/with-admin-restore-lock.sh "$restore_script"
   ~~~

   The wrapper records a fresh host case UUID, closes the marker and holds the transition lock while restoring. Record the printed UUID and backup identifier. Use the wrapper for every actual restore, including a repeat or a Business-only restore. Keep the service stopped if the wrapper fails. Grant the dedicated recovery listener read access to the newly replaced case file as described below.

If the restore fails or is interrupted, the host retains `restore.running` and denies recovery and normal access. Stop all restore clients and confirm with the database operator that their server-side operations have ended. Prepare the intended clean restore target and retry the full foreground restore with `--retry-interrupted` before the restore command. The retry creates a fresh case. Never rename or delete the running marker manually.

## Invalidate restored access

Before an incident, have the database administrator provision a dedicated local login named `umnia_recover_<operator>` with LOGIN, membership only in `umnia_admin_recovery`, and no administrative privileges or grant option. Assign it to a different person from the enrollment operator. Verify its identity against the operator roster after restoring the database.

Keep Admin and all enrollment writers stopped. Once the restore has finished and Admin migrations through 020 are installed, run the following at the physical host. Use the UUID from the current external host case file. A case invalidated under migration 003 cannot issue a grant under migration 004. For that upgrade, generate a new host case and repeat invalidation before obtaining approval. If a code predates migration 005, request fresh approval and issuance for the current case. On interruption, retry invalidation using the same case and operator. Use the named operator's matching OS account and local PostgreSQL peer authentication. Replace the example login and enter the case UUID at the prompt.

~~~sh
psql -X -h /var/run/postgresql -U umnia_recover_ari -d umnia_admin -v ON_ERROR_STOP=1
~~~

~~~sql
SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL READ COMMITTED;
\prompt 'Restore case UUID: ' restore_case
SELECT admin_recovery.invalidate_after_restore(:'restore_case'::uuid);
\q
~~~

Record success only after the statement commits. An error leaves the case open. Keep Admin disabled.

## Approve one returning administrator

At the local console, the named recovery operator checks the returning person's identity against the staff roster. Match the case UUID to the external host record and the principal UUID to that person's disabled Admin account. In the same local psql environment used for invalidation, record approval for this person.

~~~sql
\prompt 'Host restore case UUID: ' restore_case
\prompt 'Verified Admin principal UUID: ' principal
SELECT admin_recovery.approve_restore_grant(:'restore_case'::uuid, :'principal'::uuid);
~~~

Give the OS administrator the two identifiers. Keep passwords and recovery codes out of the handoff. Do not use an earlier case or an initial enrollment to recover this account.

## Issue the local recovery code

Before an incident, a database administrator creates a dedicated `umnia_issue_NAME` login with no password, administrative attributes or other memberships and grants it only `umnia_admin_grant_issuer`. Configure PostgreSQL's first matching local HBA rule for this login to require peer authentication with an explicit mapping from OS user `root` to the login. Reject TCP for this login and all other local identities. For example, for the login `umnia_issue_ari` use these rules before broader rules:

~~~text
# pg_hba.conf
local  umnia_admin  umnia_issue_ari                 peer map=umnia_issuer
host   all          umnia_issue_ari  0.0.0.0/0      reject
host   all          umnia_issue_ari  ::/0           reject
# pg_ident.conf
umnia_issuer  root  umnia_issue_ari
~~~

Review the effective rules, reload PostgreSQL, and verify the root-owned host configuration and PostgreSQL socket directory before use. Build `./cmd/admin-issue-recovery` from `services/admin-api` and install the resulting binary root-owned under `/usr/local/sbin`. Use an approved root shell retaining the foreground physical text VT. Check the console in that same execution context first. A sudo configuration that allocates a pseudo-terminal will be rejected. Keep existing sudo policy intact.

~~~sh
/usr/local/sbin/admin-issue-recovery --operator umnia_issue_ari --case "$case_id" --principal "$principal_id"
~~~

Use the current case and the approved principal UUID in the command. The issuer needs a fresh approval for each issuance. The approval and the resulting code each expire after ten minutes. Only the digest is stored in PostgreSQL. If the commit or display outcome is uncertain, have the recovery operator approve again to invalidate the earlier grant. Never redirect, photograph or copy the code into the incident record.

## Redeem the code in the local browser

Install the host binary built from `./cmd/admin-recovery-server` at `/usr/local/sbin/admin-recovery-server`, owned by root. Use a dedicated OS account and group named `umnia_admin_redeemer`. Have the DBA enable LOGIN for the matching migration-provisioned PostgreSQL role. Configure local peer authentication for that account on `umnia_admin` and reject its TCP connections before broader HBA rules.

Place the locally trusted certificate chain and matching private key in `/etc/umnia/admin-recovery/tls.crt` and `tls.key`. Give the directory and key to root with group `umnia_admin_redeemer`, modes 0750 and 0640 respectively. Set the current external case file to owner `root:umnia_admin_redeemer` and mode `0640` after each atomic replacement. Grant the listener read access to that file and read/traverse access to the locked state directory. Keep control of the case and lock with root. Start the listener from the host console.

~~~sh
sudo -u umnia_admin_redeemer /usr/local/sbin/admin-recovery-server
~~~

Open `https://rootumnia.localhost:8443/` in the browser at the physical host. Verify the hostname and certificate. Type the console code into the recovery form and submit once. Keep the result in the same tab. Closing or reloading the page loses browser access to that session. If delivery is interrupted or the code was used already, request a fresh approval and code for the same current case. Record the outcome and case UUID only.

After redemption, connect the primary security key and choose **Daftarkan kunci utama**. Complete the local browser prompt on that device. Remove it, connect a different physical device, and choose **Daftarkan kunci cadangan**. Each device generates a fresh key pair. Record the outcome only. If the tab closes or a save is uncertain, obtain fresh approval and a new code, then register both keys again.

For a one-key account, follow the password and YubiKey steps above. For a two-key account, in the same tab, reconnect the primary device and choose **Verifikasi kunci utama**. Follow its PIN or biometric prompt. After confirmation, disconnect it, connect the spare, and choose **Verifikasi kunci cadangan**. Each device must sign its own fresh challenge. If the result is uncertain or the recovery session has expired, request a fresh approval and code and repeat the ceremony with both devices. Record the case UUID and the two verification outcomes only. Keep the normal Admin service stopped until the recovery operator activates the approved principals and the OS administrator releases the gate.

## Activate and reopen

For each returning principal, the named recovery operator connects to the Admin database as above. Enter the current case and principal UUIDs. Proceed only after the function returns true and the transaction commits.

~~~sql
\prompt 'Restore case UUID: ' restore_case
\prompt 'Verified principal UUID: ' principal
SELECT admin_recovery.activate_restored_principal(:'restore_case'::uuid, :'principal'::uuid);
~~~

Activation ends that principal's restricted recovery session and keeps the host locked. Complete any other intended recoveries before reopening. Let unused approvals, codes and sessions expire. An interrupted operator can retry the same case and principal. Keep staff who have yet to complete recovery disabled.

Stop the recovery listener. At the elevated physical console, use the trusted host executable built from `services/admin-api/cmd/admin-reopen-recovery`, the current external case UUID and one activated principal. Use the same dedicated issuer identity and protected configuration as the issuance command.

~~~sh
/usr/local/sbin/admin-reopen-recovery --operator umnia_issue_ari --case "$case_id" --principal "$principal_id"
~~~

Verify the release outcome locally before restarting the normal Admin service through its approved startup configuration. If the operation fails, keep the service stopped and investigate the case, marker and database state. Reopening permits normal service startup. Use the sign-in listener after successful reopening.

## Before releasing the service

The database step disables every principal, revokes credentials, grants and sessions, consumes open challenges and records the case. Keep the host marker locked. Startup refuses a locked or missing state, and a running service returns HTTP 503 for new requests while closed. Leave Admin stopped until the activation and reopening checks above succeed.

Require evidence that pre-restore keys, sessions, grants and challenges are rejected. Re-enroll verified operators at the physical console with fresh device-generated credentials for their account profile. Only the local one-use grant may be displayed. Keep shell recording, SSH, screen sharing and redirection out of the ceremony. Record operator identities and outcomes without the grant.

Release only after verifying the new keys locally, rejection of old access, interruption safety, loopback-only IPv4/IPv6 bindings and denial from a second host and the public Business origin. Use the deployment's approved startup configuration after recovery authorization. A successful health/readiness probe alone proves only process and database availability.

[Admin authentication contract](../reviews/admin-authentication-design.md) · [Initial enrollment command](../../services/admin-api/README.md#local-initial-enrollment)
