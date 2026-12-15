# Admin recovery on Windows (Docker Compose)

Use this guide at the physical Windows host that runs UMNIA. Keep the incident record free of codes, PINs, private keys and database passwords. Record the time, case reference, operator identities and pass/fail observations.

**Roles.** The designated enrollment operator records pending staff before initial grant issuance. A different named recovery operator verifies the person, authorizes recovery and records the case. Assign these duties to different people. A business owner account grants neither authority.

The permanent Admin hostname and WebAuthn RP ID is `rootumnia.localhost`. Preserve it after restoring or replacing the host. Use a locally trusted TLS certificate covering that hostname. Physical key acceptance remains pending; virtual authenticators are used for browser testing.

## Verify the operator console

Build the [host command](../../services/admin-api/README.md#local-initial-enrollment) and run `.\admin-enroll.exe --check-console` from its directory at a classic foreground Windows console in the active physical session. Keep remote viewing and recording off. Expect `Physical console check passed.` and exit code zero. If the check fails, stop the ceremony and verify the terminal and all three standard streams. This check can run with Admin stopped and the database offline. It does not issue a code or change the restore lock.

## Provision host state before first startup

Use an elevated local PowerShell console. The default Compose bind source is `C:\Program Files\UMNIA-Admin-State`. If the deployment sets `UMNIA_ADMIN_STATE_DIR`, use that exact absolute path in every command below. Keep it on persistent local storage outside backups, volumes and the repository. Verify that only trusted host administrators and SYSTEM can modify the directory or replace it through its parent. Docker needs read access. Use the same directory across upgrades.

Run the following only on a verified new installation or a reviewed upgrade with a known clean restore history. If the state directory already exists, preserve it and investigate. If the host or its restore history is uncertain, keep Admin stopped.

~~~powershell
$config = docker compose -f deploy/windows/compose.yml config --format json | ConvertFrom-Json
if ($LASTEXITCODE) { throw 'Cannot resolve the deployed Compose configuration' }
$mount = @($config.services.'admin-api'.volumes | Where-Object { $_.target -eq '/etc/umnia/admin-state' })
if ($mount.Count -ne 1 -or $mount[0].type -ne 'bind' -or !$mount[0].read_only) { throw 'Verify Admin state bind' }
$state = $mount[0].source
~~~

For approved initial provisioning only, create the directory. During an incident use the resolved path above and proceed to containment.

~~~powershell
New-Item -ItemType Directory -Path $state -ErrorAction Stop | Out-Null
icacls $state
~~~

After verifying the ACLs and the parent directory, initialize the empty directory once.

~~~powershell
New-Item -ItemType File -Path (Join-Path $state 'normal') -ErrorAction Stop | Out-Null
~~~

Before enabling reopening, provision a permanent sibling file `$state.transition` on the verified local volume. Create it once with `New-Item -ItemType File -Path "$state.transition" -ErrorAction Stop`. Assign ownership to SYSTEM or local Administrators and restrict write access to these trustees. Grant the dedicated first-enrollment listener read-only access when provisioning it below. Protect its parent against replacement. Preserve this file across upgrades, and exclude it from backups. Restore and reopening use an exclusive handle on the same file.

## Review a local Admin request

Apply migrations through 026 and use the matching host binary. In normal mode, an existing Admin opens **Admin dan operator → Pengajuan Admin baru** and enters the full name and local login for the single YubiKey profile. Only the requester may edit or cancel it. It expires after 24 hours. Edits replace the request ID without extending the deadline.

At the physical console, independently verify the staff identity, authorization for full Admin access, latest request UUID, exact name and login. Use the dedicated enrollment account. Replace the example values with verified values and quote each argument literally. Never execute a command supplied by a requester.

```powershell
.\admin-enroll.exe --from-request --operator umnia_enroll_ari --principal 8cd01b65-6379-4de1-8b15-a64467902ccf --label 'Example staff' --local-login example.staff --reason STAFF-123
```

Expect `Pending registration confirmed. No grant issued.` The request is consumed once. Refresh the directory and verify the pending account. On failure, check the pending account and current request before retrying. Never omit `--from-request` to retry a rejected request. The OS administrator still performs the separate issuance step below.

## Issue a first-enrollment code

Complete Admin migration 010. The enrollment operator registers the staff member with `admin-enroll`. The OS administrator checks the person's identity and pending UUID against the staff roster. Build `./cmd/admin-issue-enrollment` from `services/admin-api` for the Windows host. Install the executable in an administrator-controlled directory. Use the protected issuer configuration and SCRAM login described under [Issue the local recovery code](#issue-the-local-recovery-code).

With the host in normal mode, run the following at the elevated physical console, substituting the pending staff UUID. Keep the code on that console. Record the operator, staff UUID and outcome in the enrollment record.

~~~powershell
.\admin-issue-enrollment.exe --operator umnia_issue_ari --principal $principalId
~~~

The code expires in ten minutes. If display is interrupted, verify the pending identity again and reissue to supersede the unused code. Redeem the code in the local browser as described below. Use the restore procedure for a disabled or previously enrolled identity.

## Redeem a first-enrollment code

Apply Admin migrations through 020. Keep the host in normal mode. Enable LOGIN for the migration-provisioned `umnia_admin_initial_redeemer` role, require SCRAM over the local Admin database connection, and set its unique password privately. Under `C:\Program Files\UMNIA-Admin-Enrollment`, store the locally trusted certificate chain as `tls.crt`, its private key as `tls.key`, and the role password as `umnia_admin_initial_redeemer.secret` (single UTF-8 line without a BOM). Create a dedicated standard **local** Windows account named `UmniaInitialRedeemer`. Verify that its group memberships exclude Administrators. Use the existing issuer `state-dir.txt` as the single source of the state path. Before changing the Compose bind source or selector, stop all Admin browser listeners and the normal Admin service. Compare the canonical selector with the resolved bind source before starting the services for the intended mode. On the issuer directory, give the dedicated account traverse, read attributes, read permissions, and synchronize (`X,RA,RC,S`) on this folder only. On that single selector file, grant read (`R`). Use explicit permissions without inheritance to issuer secrets. Protect the separate enrollment directory and its three files against inheritance and assign ownership to SYSTEM or local Administrators. Grant full control only to SYSTEM and local Administrators. Grant the dedicated account read/execute on the directory and read on its files. Give it read/traverse access to the deployed state directory and marker, and read-only access to the sibling `.transition` file. Keep the issuer password files and recovery credentials private to their existing operators.

Sign in locally as `UmniaInitialRedeemer` and run the trusted executable in a standard console. An elevated token or membership in Administrators prevents startup.

~~~powershell
.\admin-recovery-server.exe --initial-enrollment
~~~

### One YubiKey 4 and a local password

For a new account using this profile, include `--local-login NAME` in the physical-console enrollment command above. Use a unique lowercase login beginning with a letter. Give the account holder the login name. The holder sets the password in the local browser.

At `https://rootumnia.localhost:8443/`, exchange the enrollment code, select **Daftarkan YubiKey** and touch the key when prompted. Select **Verifikasi YubiKey** and touch it again. Enter a new local password and select **Simpan kata sandi**. Wait for **Akun Admin sudah aktif.** Switch to the sign-in listener. Sign in with the account name and password, then touch the registered key.

If this account loses its only key on a healthy host, follow [Recover a lost YubiKey for one account](#recover-a-lost-yubikey-for-one-account). For a database restore, complete host lockout and invalidation, register a fresh credential, set a new password and complete operator activation and reopening. An available YubiKey can generate a fresh credential after restore.

### Two-key enrollment

On the same host, visit `https://rootumnia.localhost:8443/`, enter the code in **Kode pendaftaran** and select **Tukar kode**. The tab can check the restricted enrollment session for up to ten minutes. Closing or refreshing the tab loses the session handle. Connect the primary device and select **Daftarkan kunci utama**. Remove it and use a different device for **Daftarkan kunci cadangan**. Reconnect the primary for **Verifikasi kunci utama**, then the spare for **Verifikasi kunci cadangan**. Complete each device's user verification prompt. After both proofs, select **Aktifkan akun Admin**. Wait for **Akun Admin sudah aktif.** Activation makes both verified credentials available for this account and ends the enrollment session. Stop the enrollment listener and switch to the sign-in listener for everyday use.

If the activation response is interrupted, keep the tab open and select **Aktifkan akun Admin** again before the original enrollment session expires. If the tab is gone or confirmation expires, have the local database administrator check the principal's current status and authorization version against the successful `initial_principal_activated` audit event for that staff UUID before restarting enrollment. If activation has not occurred and the identity is still pending, verify the person again and issue a fresh code. This revokes the previous enrollment session and retires its staged keys. Repeat both registrations and proofs with fresh device-generated key pairs. Stop this listener before starting a restore.

## Sign in to the local Admin account

Apply Admin migrations through 020; the Compose `migrate-admin` service includes migrations 017 and 018. The staff account must be active, the host marker must be `normal`, and the other browser listeners must be stopped before starting sign-in on the same loopback port.

Use a dedicated standard local Windows account named `UmniaAdminSignin`. Keep it out of Administrators. Give this account the same explicit non-inheriting traverse rights (`X,RA,RC,S`) on the issuer directory and read rights on the single `state-dir.txt` selector as the enrollment reader. Give it read/traverse access to the deployed marker directory and read-only access to the permanent transition file. Leave issuer, enrollment and recovery secrets restricted to their existing operators.

Enable LOGIN on the migration-provisioned `umnia_admin_signin` database role. Require SCRAM on its Admin loopback connection and set its unique password privately. In `C:\Program Files\UMNIA-Admin-Signin`, install the locally trusted `tls.crt`, matching `tls.key`, and single-line `umnia_admin_signin.secret`. Protect the directory and its files from inherited permissions, set the owner to SYSTEM or local Administrators, give those trustees full control, and grant only the dedicated sign-in account read/execute on the directory and read on the files. Start the host executable from a standard console as `UmniaAdminSignin`.

~~~powershell
.\admin-recovery-server.exe --sign-in
~~~

Open `https://rootumnia.localhost:8443/` on the host, connect either enrolled device and select **Masuk dengan kunci keamanan**. Complete the device's local verification and check the displayed staff identity. Select **Keluar** when finished. Sessions expire after 15 minutes of inactivity or eight hours from sign-in. Stop the sign-in listener before starting restore or enrollment.

### Recover a lost YubiKey for one account

Before the incident, apply the targeted key-loss migration. Build `./cmd/admin-issue-key-loss` under `services/admin-api` for Windows and install the binary in an administrator-controlled directory. Enable LOGIN on `umnia_admin_account_redeemer`, with a unique SCRAM password. Apply the existing sign-in HBA rules to this role, including rejection of unauthenticated local socket and loopback paths inside the container. In the protected directory `C:\Program Files\UMNIA-Admin-Signin`, create `umnia_admin_account_redeemer.secret` with the same owner and explicit private ACL as the sign-in service secret. Only SYSTEM, local Administrators and the service identity `UmniaAdminSignin` need access. The latter needs read access. Use the existing sign-in TLS files and state permissions.

Run the normal loopback listener under `UmniaAdminSignin`:

~~~powershell
.\admin-recovery-server.exe --sign-in --account-recovery
~~~

The named recovery operator connects locally using the existing SCRAM login:

~~~powershell
psql -X -h 127.0.0.1 -p 5433 -U umnia_recover_ari -W -d umnia_admin -v ON_ERROR_STOP=1
~~~

At the physical console, verify the account holder against the staff roster. Confirm the UUID of the active password-and-YubiKey account. Record the reason and a new lowercase case UUID in the external incident record. Approval immediately disables the target account and revokes its password, registered key, sessions and grants. Other accounts retain their access and the host gate stays normal. The operator records that approval with:

~~~sql
\prompt 'Key-loss case UUID: ' loss_case
\prompt 'Verified Admin principal UUID: ' principal
SELECT admin_recovery.approve_password_key_loss(:'loss_case'::uuid, :'principal'::uuid);
\q
~~~

Give the case and principal UUIDs to the issuing OS administrator. Within ten minutes, that administrator enters the same identifiers at the elevated physical console and runs:

~~~powershell
$lossCase = Read-Host 'Key-loss case UUID'
$principalId = Read-Host 'Admin principal UUID'
.\admin-issue-key-loss.exe --operator umnia_issue_ari --case $lossCase --principal $principalId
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

## Choose the procedure

- **One key lost, one available.** Follow [Revoke one lost key](#revoke-one-lost-key), then [Register a replacement key](#register-a-replacement-key). The affected Admin authorizes both changes by verifying the key they kept.
- **Both keys lost.** The recovery operator verifies identity locally against the staff roster and authorizes suspension and fresh two-key enrollment. Initial enrollment is not a reset for an existing principal. Do not create a duplicate identity or edit the database to regain access.
- **Database restore.** An Admin, Business-only or full restore requires invalidating all previous Admin credentials, sessions, grants and challenges. A service restart or temporary database outage alone does not require key replacement.

## Contain a restore

1. Sign in at the host and open PowerShell in the deployed repository. Use the same Compose project name, overrides and environment as the installed service. Verify the project and containers before taking action.

   ~~~powershell
   docker compose -f deploy/windows/compose.yml ps -a
   ~~~

2. Suspend all automatic Admin startup, stop all Admin browser listeners and stop the normal Admin API. Verify the stopped containers before modifying a database.

   ~~~powershell
   docker compose -f deploy/windows/compose.yml stop admin-api
   docker compose -f deploy/windows/compose.yml ps -a admin-api
   ~~~

3. Use the verified bind source as `$state`. For a manual restore, set `$restoreScript` to the approved foreground restore script for the intended backup. It must wait for completion and throw on error. Run it under the transition lock.

   ~~~powershell
   .\deploy\windows\Set-UmniaRestoreCase.ps1 -StateDirectory $state -CloseGate -Restore { & $restoreScript }
   ~~~

   Record the new case UUID and backup identity. For the Windows volume upgrade, run the same command with `-CloseGate` alone to prepare its required closed preflight. The upgrade then records its own fresh case and holds the locks for both deployed state directories through the actual restore. Use that final UUID. Every repeated restore requires a fresh case, including a Business-only restore. Keep Admin stopped if any step fails.

If the restore fails or is interrupted, the host retains `restore.running` and denies recovery and normal access. Stop all restore clients and confirm with the database operator that their server-side operations have ended. Prepare the intended clean restore target and retry the full foreground restore with `-RetryInterrupted` as a switch on `Set-UmniaRestoreCase.ps1`. The retry creates a fresh case. Never rename or delete the running marker manually.

## Invalidate restored access

Before an incident, have the database administrator provision a dedicated local login named `umnia_recover_<operator>` with LOGIN, membership only in `umnia_admin_recovery`, and no administrative privileges or grant option. Assign it to a different person from the enrollment operator. Verify its identity against the operator roster after restoring the database.

Keep Admin and all enrollment writers stopped. Once the restore has finished and Admin migrations through 020 are installed, run the following at the physical host. Use the UUID from the current external host case file. A case invalidated under migration 003 cannot issue a grant under migration 004. For that upgrade, generate a new host case and repeat invalidation before obtaining approval. If a code predates migration 005, request fresh approval and issuance for the current case. On interruption, retry invalidation using the same case and operator. Use the host's psql client and the deployment's Admin loopback port (default 5433). Replace the example login and enter its password at the private prompt.

~~~powershell
psql -X -h 127.0.0.1 -p 5433 -U umnia_recover_ari -W -d umnia_admin -v ON_ERROR_STOP=1
~~~

~~~sql
SET SESSION CHARACTERISTICS AS TRANSACTION ISOLATION LEVEL READ COMMITTED;
\prompt 'Restore case UUID: ' restore_case
SELECT admin_recovery.invalidate_after_restore(:'restore_case'::uuid);
\q
~~~

Record success only after the statement commits. An error leaves the case open. Keep Admin stopped.

## Approve one returning administrator

At the local console, the named recovery operator checks the returning person's identity against the staff roster. Match the case UUID to the external host record and the principal UUID to that person's disabled Admin account. In the same local psql environment used for invalidation, record approval for this person.

~~~sql
\prompt 'Host restore case UUID: ' restore_case
\prompt 'Verified Admin principal UUID: ' principal
SELECT admin_recovery.approve_restore_grant(:'restore_case'::uuid, :'principal'::uuid);
~~~

Give the OS administrator the two identifiers. Keep passwords and recovery codes out of the handoff. Do not use an earlier case or an initial enrollment to recover this account.

## Issue the local recovery code

Before an incident, a database administrator creates a dedicated `umnia_issue_NAME` login with no administrative attributes or other memberships and grants it only `umnia_admin_grant_issuer`. Use a unique password set privately through PostgreSQL's interactive password prompt. Ensure the effective host connection requires SCRAM-SHA-256. Reject connections as this role through untrusted sources, including local container sockets. Restrict Docker administration to trusted host administrators.

Provision `C:\Program Files\UMNIA-Admin-Issuer` on the Admin host with inheritance disabled. Give SYSTEM and local Administrators full control. For deployments with a first-enrollment listener, apply only the read and traverse exceptions described in [Redeem a first-enrollment code](#redeem-a-first-enrollment-code). Keep issuer password files private to SYSTEM and local Administrators. From a trusted local editor with backup, sync and recording disabled, store the resolved state-directory path in `state-dir.txt` and the unique PostgreSQL password in `umnia_issue_NAME.secret`. Each is a single UTF-8 line without a BOM. Set the owner of the directory and each file to SYSTEM or the built-in Administrators group. Verify ownership and access rules before adding the password. Exclude the credential directory from database backups.

Build `./cmd/admin-issue-recovery` from `services/admin-api` for the host and install the executable in an administrator-controlled directory. At an elevated classic foreground console, the OS administrator runs:

~~~powershell
.\admin-issue-recovery.exe --operator umnia_issue_ari --case $caseId --principal $principalId
~~~

Use the current case and the approved principal UUID in the command. The issuer needs a fresh approval for each issuance. The approval and the resulting code each expire after ten minutes. Only the digest is stored in PostgreSQL. If the commit or display outcome is uncertain, have the recovery operator approve again to invalidate the earlier grant. Never redirect, photograph or copy the code into the incident record.

## Redeem the code in the local browser

Have the DBA enable LOGIN for the migration-provisioned `umnia_admin_redeemer` role, set its unique password privately and require SCRAM on its local connection to the Admin database. Apply the same trusted-owner and restricted ACL procedure used for the issuer to a separate directory, `C:\Program Files\UMNIA-Admin-Recovery`. Install the locally trusted certificate chain as `tls.crt`, its matching private key as `tls.key` and the database password as a single UTF-8 line in `umnia_admin_redeemer.secret`. Keep these files outside database backups. The listener uses the protected state-directory setting established for the issuer.

Build the Windows executable from `./cmd/admin-recovery-server` in `services/admin-api` and install it in an administrator-controlled directory. Start it there from the elevated local console.

~~~powershell
.\admin-recovery-server.exe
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

~~~powershell
.\admin-reopen-recovery.exe --operator umnia_issue_ari --case $caseId --principal $principalId
~~~

Verify the release outcome locally before restarting the normal Admin service through its approved startup configuration. If the operation fails, keep the service stopped and investigate the case, marker and database state. Reopening permits normal service startup. Use the sign-in listener after successful reopening.

## Release criteria

The database step disables every principal, revokes credentials, grants and sessions, consumes open challenges and records the case. Keep the host marker locked. Startup refuses a locked or missing state, and a running service returns HTTP 503 for new requests while closed. Leave Admin stopped until the activation and reopening checks above succeed.

The recovery operator must verify invalidation and identify each returning person locally. Each person must register and verify fresh credentials for their account profile. Old keys, cookies and unused grants must fail. Interrupting or repeating recovery must keep the gate closed and a second restore must invalidate the newly issued credentials again. Record results, not secret values.

Before reopening Admin, check on the host that only the approved loopback listener is published and that the public site and a second machine cannot reach Admin or its recovery screen. A probe from the host is only a service availability check. Read the grant at the physical console only. Keep screen sharing, recording and remote assistance off throughout the ceremony.

[Admin authentication contract](../reviews/admin-authentication-design.md) · [Initial enrollment command](../../services/admin-api/README.md#local-initial-enrollment)
