# Admin recovery ceremony acceptance

Status: **PARTIAL**. On 2026-12-10, the Windows Compose run against exact commit [`8597fc3`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/8597fc3592b464d75d533ebbc932c35b364c184e) passed steps 1-11, except for the second-machine probes in step 10. Automated Linux restore, browser and network checks passed on a Hyper-V VM. The [follow-up Windows probes](#windows-deployment-ports-2026-12-11) cover the live sign-in and database ports. The [Linux VM console follow-up](#linux-vm-console-recovery-2026-12-11) covers issuance, reopening and sign-in with two virtual keys. Physical FIDO2 device acceptance remains open.

## Windows environment

- Host: Windows 11 with Docker Desktop (`desktop-linux` context). Disposable Compose project `umnia-recacc` on `deploy/windows/compose.yml`, using `git archive` of `8597fc3`.
- Host executables were built from the same archive with `go1.26.12` (`GOOS=windows`, `CGO_ENABLED=0`, `-trimpath`). Their SHA-256 digests are recorded in the evidence (`build.txt`, `host-setup.txt`).
- The recovery operator worked in an elevated classic conhost at the physical console. The first-enrollment and sign-in listeners ran as the standard local accounts `UmniaInitialRedeemer` and `UmniaAdminSignin`.
- Authenticators: Playwright CDP virtual CTAP2 authenticators only. Physical FIDO2 acceptance is still pending.
- Principals: A = `48a5cc87-7f09-48c3-8a7f-7124579975d3` (returning Admin), B = `7398385a-6994-432a-bc11-addd37772687` (pending, holds the fixture grant).
- Environment deviations:
  - Business PostgreSQL was published on `127.0.0.1:15432` and web on `127.0.0.1:13000`.
  - The networks used explicit subnets `10.247.10.0/24` and `10.247.11.0/24` because the Docker address pools were exhausted.
  - An unrelated local PostgreSQL container was stopped for the run and restarted afterwards on the same volume.
  - The `::1`/`:::5432` listeners in the probe tables belong to a pre-existing Docker Desktop extension. They are not UMNIA listeners.

## Results (Windows)

Key pairs: K1/K2 from first enrollment, K3/K4 from the first recovery, K5/K6 from the second restore and K7/K8 from the Business-only restore. C1 is the session cookie for A, held in the driver's memory only.

| Step | Observed result | Evidence |
| --- | --- | --- |
| 1 Baseline | `admin-enroll` registered two pending principals (A and B). A redeemed the first-enrollment code and registered and proved K1/K2. A was activated and signed in with each key. The acceptance fixture grant G_F was inserted for B, with only its digest stored. Snapshot S1 covered both databases. | `operator-steps.txt`, `driver-transcript.txt`, `db-state-s1.txt`, `snapshots.txt` |
| 2 Gate-close probe | With admin-api still running, `-CloseGate` without a restore produced `restore.lock` and case `b0d08ac7-…`. With C1 attached, 8443 `/auth/session` returned 503, and 8081 `/healthz` and `/readyz` both returned 503. | `restore-cases.txt`, `probes-step2.txt` |
| 3 Restore and interruption | A simulated failed restore (pg_restore exit 1) left `restore.running`. admin-api exited with code 78, and the recovery and sign-in listeners refused to start. `-RetryInterrupted` restored S1 under a new case `b2ffdbf2-1e2a-44bf-b43f-9282e3f6d148` and produced `restore.lock`. | `restores.txt`, `restore-cases.txt`, `admin-api.txt`, `listeners.txt` |
| 4 Invalidate | Running invalidation twice on the same case succeeded both times. Afterwards, K1/K2, the C1 sessions and G_F were revoked, and A and B were disabled. The sign-in listener still refused to start. | `recovery-sql.txt`, `db-state-step4.txt`, `listeners.txt` |
| 5 Restart while locked | After a Docker Desktop restart, the marker remained `restore.lock` and the case was unchanged. admin-api exited with code 78, nothing listened on 8081 or 8443, and the sign-in and initial-enrollment listeners refused to start. | `admin-api.txt`, `probes-step5.txt`, `listeners.txt` |
| 6 Approve and interrupted recovery | After approval, the operator redeemed the code, registered only the primary key and closed the tab. A replay of the old code returned 403, and the gate stayed closed. After a second approval, A redeemed a new code and registered and proved K3/K4. | `driver-transcript.txt`, `probes-step6.txt` |
| 7 Reopen | The reopen attempt before activation was refused with "database has not confirmed readiness for this case and principal". After activation, the reopen succeeded and admin-api reported healthy, with `/readyz` returning 204. K3 and K4 both signed in. C1 returned 401, and the unused G_F code returned 403. | `operator-steps.txt`, `probes-step7.txt`, `driver-transcript.txt` |
| 8 Second restore | Snapshot S2 was restored under the new case `f6fd52d9-de30-4f75-908b-f106ad2ed25c` and invalidated, which revoked K3/K4 in the database. admin-api exited with code 78 while locked. After K5/K6 registration, activation and reopen, the K3 and K4 browser sign-ins returned 403 and K5/K6 signed in. | `restore-cases.txt`, `db-state-step8.txt`, `admin-api.txt`, `driver-transcript.txt` |
| 9 Business-only restore | Restoring only the Business database still closed the gate under case `6cda6427-e957-484b-a156-819063e0d7fd` and required invalidation, approval, activation and reopen. Afterwards, the K5 sign-in returned 403, and K7 and K8 both signed in. | `restores.txt`, `db-state-step9.txt`, `operator-steps.txt`, `driver-transcript.txt` |
| 10 Exposure | Every Compose port was published on `127.0.0.1` only, and 8443 listened on `127.0.0.1` and `::1`. business-api, postgres-business, rustfs and web were attached only to the default network, where `postgres-admin` did not resolve. `umnia_business` could not log in to `umnia_admin`. Neither port 13000 nor port 8080 served any Admin route. **Second-machine probes: PENDING.** | `probes-step10.txt` |
| 11 Audit immutability | UPDATE and DELETE on `admin_auth.audit_events` were denied for `umnia_admin_signin`, `umnia_admin_redeemer`, `umnia_admin_initial_redeemer` and `umnia_recover_acc`. The final audit log held 11 `admin_signin` events (8 successful, 3 failed) plus the initial and restore action counts. | `audit-immutability.txt`, `db-state-audit-final.txt` |

Teardown was verified: Compose volumes, the certificate, the host directories and both local accounts were removed, and the unrelated container was restarted on the same volume (`teardown.txt`, `preflight-post-*.txt`).

## Run deviations

- **K1/K2 browser denial was not run.** The operator closed the K1/K2 browser window after step 1, which discarded those virtual authenticators. The database shows K1/K2 revoked since the step 4 invalidation. Sign-in only accepts verified, non-revoked credentials.
- **Test-helper assumption.** `admin-browser-keys.mjs` expects the CI fixture user handle `sha256(principal)`, but the real `admin-enroll` assigns a random 32-byte handle. The acceptance copy compares the handle with the stored value instead. Two early first-enrollment attempts failed on this check before the patched helper passed. This is not a product defect.
- **Audit reason truncated.** One audit reason typed by the operator was truncated because the pasted command wrapped across lines. The operator reported this; the evidence files do not capture it.
- **psql transport.** Recovery-operator SQL ran through `docker compose exec` over the admin network with SCRAM and a private password prompt. The runbook specifies host psql (W136-139).
- **Gate-close probe.** Step 2 used `-CloseGate` without a restore, as the CI does. This was a labelled deviation.

## Findings for follow-up (not fixed here)

1. The Windows Compose `postgres-admin` service does not provide the `pg_hba` hardening that W165 requires: reject the dedicated issuer, redeemer and sign-in roles on the container socket and loopback, and require SCRAM elsewhere. The acceptance harness added these rules itself (`db-roles.txt`).
2. `C:\Program Files\UMNIA-Admin-State.case` inherits `BUILTIN\Users:(RX)` from its parent (`host-acl-*.txt`). Decide whether the case file needs explicit, non-inherited permissions.
3. "Contain a restore" (W107-130) does not say that `Set-UmniaRestoreCase.ps1` must run elevated. In practice the state directory is writable only by SYSTEM and Administrators, so it does.
4. W15 says "Docker needs read access" but does not name the account. In this run, the inherited `Users:(RX)` provided it.
5. The runbook assumes host psql (W136-139). No host psql was used here (see deviations).
6. `/readyz` returns 204 when ready (`services/admin-api/main.go` readyz handler). Neither recovery runbook states a status code, so this is not a runbook defect. Only the acceptance plan expected 200.

## Evidence

The evidence is stored under the ignored local path `.local/qa/admin-recovery-acceptance-20261210T021508Z/windows/evidence/`. Codes, passwords, cookies and credential IDs are excluded. The SHA-256 of `SHA256SUMS` is `5a73b3d7c4b72c0719e5d1606310e47ad7dbce90e046e2b95184fb2ad58965af`.


## Linux VM results (2026-12-10)

The disposable Hyper-V guest ran Ubuntu 24.04.5 and native PostgreSQL 16.16. The installed binaries were built from `8597fc3`. The SQL and Chromium fixtures came from `430bdbc`.

| Check | Observed result |
| --- | --- |
| Database and browser | Fresh and retained migrations and 11 SQL fixtures passed. Chromium ran inside the guest at the local Admin origin with virtual authenticators and fixture grants. Enrollment, sign-in, single-key revocation, replacement, recovery key proofs and grant replay rejection passed. |
| Interrupted and repeated restore | Closing the gate returned HTTP 503 from both API probes. A truncated dump left `restore.running`. Retrying restored both databases and left `restore.lock`. Invalidation succeeded twice for the same case. A subsequent Business-only restore created another case and Admin sign-in remained closed. |
| Boot with a locked gate | After the powered-off VM started again, the case matched the pre-shutdown record and `restore.lock` persisted. Starting the Admin API returned exit 78. Both sign-in and initial enrollment refused startup. |
| Network and audit | Windows reached the guest SSH positive control over IPv4 and link-local IPv6. The four tested Admin and database ports refused or timed out on both addresses. Runtime roles were denied updates and deletes on the audit table. |

This run ended before positive console issuance and reopening. The Windows Admin stack was offline during this run. The VM was retained in its locked state. The early post-teardown preflight was run while services were deployed and does not establish a teardown result.

Local evidence is under `.local/qa/admin-recovery-acceptance-20261210T021508Z/linux/evidence/`. The SHA-256 of the manifest covering 25 scanned files is `854cac8fa23db2becd454346a8790a9865fca0b1031d8e434290e13d638a4379`. See `host/locked-boot.txt`, `host/fixture-results.txt`, `host/remote-exposure-from-host.txt` and `vm/restore-cases.txt`.

## Windows reverse probe (2026-12-10)

The Ubuntu VM tested the Windows Hyper-V Default Switch addresses while a disposable Windows Compose project served the Admin API and database on loopback. Before and after the guest probes, Windows received HTTP 204 from the Admin readiness endpoint on port 8081 and opened a TCP connection to PostgreSQL on port 15433. The guest resolved the Windows neighbor on both IPv4 and link-local IPv6. Connections to both ports on both addresses were refused or timed out.

The test used 15433 because another service occupied 5433. The deployment ports were tested in the follow-up below. The disposable project was removed after the test.

Local evidence is in `.local/qa/windows-reverse-probe-20261210-225635/results.txt` (SHA-256 `325429dfa95ae5ae29c9959d73d3960cc0a3e3bb8f3d758745f59d038cef1c43`).

## Windows deployment ports (2026-12-11)

The Windows acceptance deployment used a fresh Admin PostgreSQL volume and the dedicated local sign-in account. The operator reported successful role provisioning and started the sign-in listener in normal mode. It listened on both loopback addresses. The Ubuntu VM tested the Windows Default Switch IPv4 and link-local IPv6 addresses.

| Windows service | Windows control before and after the VM probes | Connection from VM over IPv4 / IPv6 |
| --- | --- | --- |
| Admin PostgreSQL (5433) | TCP connected on 127.0.0.1, Docker reported the loopback publication, and PostgreSQL accepted connections locally. | Timed out / timed out |
| Admin sign-in (8443) | HTTPS GET at `https://rootumnia.localhost:8443/` returned 200 with certificate and hostname validation. | Timed out / timed out |

The guest resolved the Windows link-layer neighbor for both addresses. Local evidence is under `.local/qa/windows-deployment-probe-20261211/`. SHA-256 digests are `4515238a994380d63d832b89c561a374762e31a4f8cfab02791b0c010ecd1b4e` for `5433.txt` and `1bdf27bdc6915ce180bd320982d038399469a7e4ffdf580aff560fc3d983ff4a` for `8443.txt`.

## Native Linux restore interrupted during a transaction (2026-12-11)

The Ubuntu VM ran the restore wrapper against an isolated PostgreSQL 16 cluster and a private mount of the Admin state directory. A data-only dump contained two rows with quantities 12 and 17. Before restoring, the test changed the first quantity to 30.

The restore deleted both rows and loaded the dump inside a transaction. Once PostgreSQL reported that the transaction was paused before commit, the wrapper rejected a concurrent retry and preserved the case identifier. Terminating the database backend caused the restore command to fail. The previous total of 47 remained visible, the gate retained its running marker, and an ordinary retry was refused.

An explicit interrupted-restore retry read the same dump and restored both original rows under a fresh case identifier. The gate ended at restore.lock. The test database was stopped afterwards. This check covers interruption of a database connection during a transaction on a disposable table.

## Linux VM console recovery (2026-12-11)

On the Ubuntu Hyper-V guest `umnia-acc`, the operator used the VMConnect basic console and the [VM-only recovery build from PR 51](https://github.com/ch0c01dxyz/UMNIA-APP/pull/51) at `2ec6268`. The operator entered the eight-digit PIN into the approved browser tab. Both replacement virtual keys completed registration and proof. Activation returned true and the account had two verified keys.

After the operator ran `op5`, the host marker was `normal` and `restore.lock` was absent. The normal Admin API readiness endpoint returned 204 and the sign-in page returned HTTPS 200. Separate primary and spare sign-ins each returned 204 and established a session that returned 200. The test driver then discarded both virtual keys.

With normal sign-in running, the in-guest checks observed only loopback bindings for PostgreSQL, the Business API, the Admin API and the Admin sign-in listener. PostgreSQL denied the Business role access to the Admin database and the Admin role access to the Business database. GET and POST returned 404 for all seven tested Admin paths on the Business API. The native web frontend was outside this probe.

Local evidence is under `.local/qa/guest-recovery-pin-20261211/`. The SHA-256 digests are `93daf047f119d627545f019cc52f86ea4a1b9716edb91034b925d0d4567a3b83` for `acceptance.txt` and `3f4dcd0f9d37b4bbadeb8dc0465704d20b3335cd525c742ae9644f2ee2abfb05` for `post-reopen.txt`.

## Physical YubiKey 4 compatibility (2026-12-11)

The operator completed the Windows Chrome test with their USB YubiKey 4 at the isolated relying party `umnia-key-test.localhost`. Chrome created a non-discoverable ES256 credential and requested an assertion for that credential. The verifier checked user presence at both steps and validated the assertion signature. The local result was recorded at 06:40 UTC with SHA-256 `dc5e2cfb2f31ffa554fbfe1384177ed735dba380ec64e22d84c0ed8b84827175`.

The Admin browser tests for [single-key enrollment and sign-in](https://github.com/ch0c01dxyz/UMNIA-APP/pull/53) and [recovery of one account](https://github.com/ch0c01dxyz/UMNIA-APP/pull/54) passed with virtual U2F devices.

At 06:48 UTC, the operator used the same physical key in Windows Chrome at the Admin origin on port 8443. The Admin listener ran on an isolated Ubuntu VM with a disposable PostgreSQL account. Registration, proof of possession, activation and password-plus-key sign-in succeeded. The assertion endpoint returned 204, the session identified the expected principal, and the session endpoint returned 401 after logout. The fixture supplied the initial enrollment grant and password. Physical console issuance and lost-key recovery were outside this walkthrough.

The SHA-256 digest of the application walkthrough result is 247f25e5124d6b7c39aea863cad815fc0230eb0a7eda8c6337b6d41f8cf44f72. The temporary listeners, database service and SSH tunnel were stopped after verification.

At 06:54 UTC, the operator completed the targeted key-loss scenario on the same disposable account. Approval disabled the account and revoked its existing credential. The operator registered and proved a fresh credential on the same physical YubiKey 4. Sign-in with the new password and credential returned the original principal, and logout ended the session. The fixture verified that the old credential stayed revoked. The SHA-256 digest of the recovery result is `3a56f97350d4cc82b95b444cb7e82cf348b45b66284960785883f62346e525af`.

The fixture used separate PostgreSQL approval and issuance roles. The operator reused one physical device for this test. The two-account isolation check used virtual keys in PR #54.

In a separate targeted recovery case, the operator ran the merged issuer as root at the Ubuntu guest console through Hyper-V VMConnect and confirmed that the code appeared. The same command had refused to run through SSH. The database recorded one successful approval by the recovery role and one successful issuance by the issuer role for the same case and principal. The approval was consumed. The unused test grant was revoked before the disposable database was stopped. The original Admin API and sign-in service remained active.

Console verification result SHA-256: `2f529033f7e0eb902444ad2b728fc8e853fb244b6305d193c75d9b337892533b`. This run verified guest-console issuance. Redemption and physical-key re-enrollment were exercised in the preceding run with a separately issued test grant.
