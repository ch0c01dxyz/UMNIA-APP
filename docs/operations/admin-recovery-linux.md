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

## Select the incident

| Event | Operator action |
| --- | --- |
| One key lost | Record the loss. Arrange revocation of the missing credential and active sessions, then register and verify a replacement using the remaining trusted key. Key management awaits implementation. |
| Both keys lost | Have the separate recovery operator verify the staff member locally and authorize suspension and two-key re-enrollment. Never substitute a new account or an initial grant for recovery of the existing identity. |
| Any UMNIA database restored | Close Admin before the restore, invalidate all earlier Admin access and require new primary and spare credential pairs for every returning administrator. This also applies to a Business-only restore. |
| Database outage or service restart | Diagnose service readiness. Key rotation is required when a restore occurs. |

## Close Admin for a restore

1. On the intended host, inspect the service, then prevent systemd from starting it across a reboot.

   ~~~sh
   systemctl show umnia-admin-api.service -p FragmentPath -p ActiveState -p UnitFileState
   sudo systemctl disable --now umnia-admin-api.service
   if sudo test -f /etc/umnia/admin-state/normal; then
       sudo mv -Tn /etc/umnia/admin-state/normal /etc/umnia/admin-state/restore.lock
   fi
   sudo sync -f /etc/umnia/admin-state
   sudo test -f /etc/umnia/admin-state/restore.lock && sudo test ! -e /etc/umnia/admin-state/normal
   systemctl is-active umnia-admin-api.service
   systemctl is-enabled umnia-admin-api.service
   ~~~

   Expect inactive and disabled. These status commands return nonzero for those expected states. Disabling a unit prevents normal automatic startup; manual starts and deployment automation are still possible. Suspend any other startup mechanism and keep the Admin listener closed. If closure cannot be maintained throughout the restore, stop and escalate. Keep the public Business service separate.

2. Before each actual restore, including a Business-only restore, generate a fresh host case UUID and replace the external case file. Keep the protected parent directory and this file outside every database backup. Stop if any command fails. Record the UUID and backup identifier in the incident record, then perform the authorized restore with Admin stopped.

   ~~~sh
   sudo sh -ec 'umask 077
     tmp=$(mktemp /etc/umnia/.restore-case.XXXXXX)
     cat /proc/sys/kernel/random/uuid > "$tmp"
     mv -Tf "$tmp" /etc/umnia/admin-state.case
     sync -f /etc/umnia
     cat /etc/umnia/admin-state.case'
   ~~~

3. If the machine restarts or the restore is repeated, verify the service is still inactive before proceeding. Treat each restore as a new recovery case.

## Invalidate restored access

Before an incident, have the database administrator provision a dedicated local login named `umnia_recover_<operator>` with LOGIN, membership only in `umnia_admin_recovery`, and no administrative privileges or grant option. Assign it to a different person from the enrollment operator. Verify its identity against the operator roster after restoring the database.

Keep Admin and all enrollment writers stopped. Once the restore has finished and Admin migrations through 008 are installed, run the following at the physical host. Use the UUID from the current external host case file. A case invalidated under migration 003 cannot issue a grant under migration 004. For that upgrade, generate a new host case and repeat invalidation before obtaining approval. If a code predates migration 005, request fresh approval and issuance for the current case. On interruption, retry invalidation using the same case and operator. Use the named operator's matching OS account and local PostgreSQL peer authentication. Replace the example login and enter the case UUID at the prompt.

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

Place the locally trusted certificate chain and matching private key in `/etc/umnia/admin-recovery/tls.crt` and `tls.key`. Give the directory and key to root with group `umnia_admin_redeemer`, modes 0750 and 0640 respectively. Grant that account read access to the current external case file after each atomic replacement and read/traverse access to the locked state directory. Keep control of the case and lock with root. Start the listener from the host console.

~~~sh
sudo -u umnia_admin_redeemer /usr/local/sbin/admin-recovery-server
~~~

Open `https://rootumnia.localhost:8443/` in the browser at the physical host. Verify the hostname and certificate. Type the console code into the recovery form and submit once. Keep the result in the same tab. Closing or reloading the page loses browser access to that session. If delivery is interrupted or the code was used already, request a fresh approval and code for the same current case. Record the outcome and case UUID only.

After redemption, connect the primary security key and choose **Daftarkan kunci utama**. Complete the local browser prompt on that device. Remove it, connect a different physical device, and choose **Daftarkan kunci cadangan**. Each device generates a fresh key pair. Record the outcome only. If the tab closes or a save is uncertain, obtain fresh approval and a new code, then register both keys again.

In the same tab, reconnect the primary device and choose **Verifikasi kunci utama**. Follow its PIN or biometric prompt. After confirmation, disconnect it, connect the spare, and choose **Verifikasi kunci cadangan**. Each device must sign its own fresh challenge. If the result is uncertain or the recovery session has expired, request a fresh approval and code and repeat the ceremony with both devices. Record the case UUID and the two verification outcomes only. Keep the normal Admin service stopped and the restore lock in place after verification. Activation and reopening remain pending.

## Before releasing the service

The database step disables every principal, revokes credentials, grants and sessions, consumes open challenges and records the case. Keep the host marker locked. Startup refuses a locked or missing state, and a running service returns HTTP 503 for new requests while closed. Normal Admin sign-in and release authorization are pending. Leave Admin stopped after invalidation.

When the recovery workflow becomes available, require evidence that pre-restore keys, sessions, grants and challenges are rejected. Re-enroll verified operators at the physical console with two new device-generated key pairs each. Only the local one-use grant may be displayed. Keep shell recording, SSH, screen sharing and redirection out of the ceremony. Record operator identities and outcomes without the grant.

Release only after verifying the new keys locally, rejection of old access, interruption safety, loopback-only IPv4/IPv6 bindings and denial from a second host and the public Business origin. Use the deployment's approved startup configuration after recovery authorization. A successful health/readiness probe alone proves only process and database availability.

[Admin authentication contract](../reviews/admin-authentication-design.md) · [Initial enrollment command](../../services/admin-api/README.md#local-initial-enrollment)
