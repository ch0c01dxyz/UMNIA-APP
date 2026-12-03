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

## Before releasing the service

The host-side recovery gate, credential invalidation, registration and session checks are pending implementation. Until available, the supported action after a real restore is containment. The pending-registration command cannot recover an existing account. Avoid direct edits to credentials or audit records.

When the recovery workflow becomes available, require evidence that pre-restore keys, sessions, grants and challenges are rejected. Re-enroll verified operators at the physical console with two new device-generated key pairs each. Only the local one-use grant may be displayed. Keep shell recording, SSH, screen sharing and redirection out of the ceremony. Record operator identities and outcomes without the grant.

Release only after verifying the new keys locally, rejection of old access, interruption safety, loopback-only IPv4/IPv6 bindings and denial from a second host and the public Business origin. Use the deployment's approved startup configuration after recovery authorization. A successful health/readiness probe alone proves only process and database availability.

[Admin authentication contract](../reviews/admin-authentication-design.md) · [Initial enrollment command](../../services/admin-api/README.md#local-initial-enrollment)
