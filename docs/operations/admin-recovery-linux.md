# Admin recovery on Linux (native PostgreSQL and systemd)

Work at the physical Linux console. The enrollment operator records pending staff before initial grant issuance. A different named recovery operator verifies identity, approves recovery and records its reason. Keep a case record outside database backups. Do not record enrollment codes, PINs, private keys or connection secrets.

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
   systemctl is-active umnia-admin-api.service
   systemctl is-enabled umnia-admin-api.service
   ~~~

   Expect inactive and disabled. These status commands return nonzero for those expected states. Disabling a unit prevents normal automatic startup; manual starts and deployment automation are still possible. Suspend any other startup mechanism and keep the Admin listener closed. If closure cannot be maintained throughout the restore, stop and escalate. Keep the public Business service separate.

2. Record the backup identifier and restore scope. Perform the separately authorized PostgreSQL restore procedure. Leave Admin disabled. A restored login row or a successful migration is not evidence of valid current access.

3. If the machine restarts or the restore is repeated, verify the service is still inactive before proceeding. Treat each restore as a new recovery case.

## Invalidate restored access

Before an incident, have the database administrator provision a dedicated local login named `umnia_recover_<operator>` with LOGIN, membership only in `umnia_admin_recovery`, and no administrative privileges or grant option. Assign it to a different person from the enrollment operator. Verify its identity against the operator roster after restoring the database.

Keep Admin and all enrollment writers stopped. Once the restore has finished and Admin migrations through 003 are installed, run the following at the physical host. Use a fresh case UUID for each restore and keep it in the incident record outside the backup. On interruption, retry the same case with the same operator. Use the named operator's matching OS account and local PostgreSQL peer authentication. Replace the example login and enter the case UUID at the prompt.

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

## Before releasing the service

The database step disables every principal, revokes credentials, grants and sessions, consumes open challenges and records the case. The host-side gate, replacement-key registration and login verification are still pending. Keep Admin closed until these controls are available.

When the recovery workflow becomes available, require evidence that pre-restore keys, sessions, grants and challenges are rejected. Re-enroll verified operators at the physical console with two new device-generated key pairs each. Only the local one-use grant may be displayed. Keep shell recording, SSH, screen sharing and redirection out of the ceremony. Record operator identities and outcomes without the grant.

Release only after verifying the new keys locally, rejection of old access, interruption safety, loopback-only IPv4/IPv6 bindings and denial from a second host and the public Business origin. Use the deployment's approved startup configuration after recovery authorization. A successful health/readiness probe alone proves only process and database availability.

[Admin authentication contract](../reviews/admin-authentication-design.md) · [Initial enrollment command](../../services/admin-api/README.md#local-initial-enrollment)
