# Admin recovery on Windows (Docker Compose)

Use this guide at the physical Windows host that runs UMNIA. Keep the incident record free of codes, PINs, private keys and database passwords. Record the time, case reference, operator identities and pass/fail observations.

**Roles.** The designated enrollment operator records pending staff before initial grant issuance. A different named recovery operator verifies the person, authorizes recovery and records the case. Assign these duties to different people. A business owner account grants neither authority.

## Choose the procedure

- **One key lost, one available.** The recovery operator records the loss and arranges revocation of the missing credential and existing sessions before a replacement is registered. The affected administrator keeps the spare and verifies it personally. Key management is a planned feature.
- **Both keys lost.** The recovery operator verifies identity locally against the staff roster and authorizes suspension and fresh two-key enrollment. Initial enrollment is not a reset for an existing principal. Do not create a duplicate identity or edit the database to regain access.
- **Database restore.** An Admin, Business-only or full restore requires invalidating all previous Admin credentials, sessions, grants and challenges. A service restart or temporary database outage alone does not require key replacement.

## Contain a restore

1. Sign in at the host and open PowerShell in the deployed repository. Use the same Compose project name, overrides and environment as the installed service. Verify the project and containers before taking action.

   ~~~powershell
   docker compose -f deploy/windows/compose.yml ps -a
   ~~~

2. Before any restore, stop the Admin API and verify it is stopped. Preserve the case record outside the database backup.

   ~~~powershell
   docker compose -f deploy/windows/compose.yml stop admin-api
   docker compose -f deploy/windows/compose.yml ps -a admin-api
   ~~~

3. Suspend any automation that can start Admin, including scheduled Compose startup. Keep the service stopped across restarts and repeat restores. If closure cannot be assured, pause the restore and escalate to the recovery operator. Leave public Business ingress free of Admin routes, credentials and recovery instructions.
4. Perform the authorized database-specific restore under the deployment's backup procedure. Record which backup was used. Never treat starting PostgreSQL, rerunning migrations or a healthy probe as a completed identity recovery.

## Release criteria

**Current release boundary:** the automatic restore gate, all-account invalidation, key registration and login verification are pending. Keep Admin closed after a real restore. The pending-registration tool does not complete recovery.

Once that workflow ships, the recovery operator must verify invalidation and identify each returning person locally. Each person must register and verify two freshly generated credential pairs. Old keys, cookies and unused grants must fail. Interrupting or repeating recovery must keep the gate closed and a second restore must invalidate the newly issued credentials again. Record results, not secret values.

Before reopening Admin, check on the host that only the approved loopback listener is published and that the public site and a second machine cannot reach Admin or its recovery screen. A probe from the host is only a service availability check. Read the grant at the physical console only. Keep screen sharing, recording and remote assistance off throughout the ceremony.

[Admin authentication contract](../reviews/admin-authentication-design.md) · [Initial enrollment command](../../services/admin-api/README.md#local-initial-enrollment)
