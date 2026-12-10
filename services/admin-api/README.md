# Admin API

`GET /healthz` returns 204 while HTTP is serving. `GET /readyz` returns 204 when a live query confirms the expected Admin database and runtime role, or 503 on failure. The service exposes only these operational probes.

The host restore gate is checked before binding and on every request. A missing, malformed or locked state prevents startup (exit 78). Closing the gate on a running service returns HTTP 503. The service never creates or clears the host marker. Provision it once before starting the service. See [Windows host setup](../../docs/operations/admin-recovery-windows.md#provision-host-state-before-first-startup) or [Linux host setup](../../docs/operations/admin-recovery-linux.md#provision-host-state-before-first-startup).

## Windows Compose

Run `docker compose -f deploy/windows/compose.yml up --build -d --wait admin-api` from the repository root. Set `UMNIA_ADMIN_DB_PASSWORD` to the password provisioned for the Admin runtime role. Probe `http://127.0.0.1:8081/readyz`. The one-shot `migrate-admin` service applies the Admin SQL migration on the isolated admin network before the API starts.

## Native Linux

Provision PostgreSQL with `deploy/linux/configure-postgres.sh`. Build from `services/admin-api` with `go build -o admin-api .` and install the binary as `/usr/local/bin/admin-api`. Create `/etc/umnia/admin-api.env` owned by root with mode 0600. Set `PGPASSWORD` to the provisioned Admin runtime password. The unit connects to PostgreSQL on loopback by default. Set `PGPORT` for a non-default database port. The database and role are fixed to `umnia_admin`.

Install `deploy/linux/umnia-admin-api.service` under `/etc/systemd/system/`, run `systemctl daemon-reload`, then `systemctl enable --now umnia-admin-api`. Check `systemctl is-active umnia-admin-api` and `curl -f http://127.0.0.1:8081/readyz`.


## Authentication storage

Both deployment paths apply [the Admin migration](migrations/001_admin_auth.sql) inside a transaction. The restricted login `umnia_admin` can connect and run the probes. The non-login role `umnia_admin_migrator` owns the database and the private `admin_auth` schema. Bootstrap applies migrations on fresh and retained databases. The migration rejects unexpected owners, role memberships or grants. Replay verifies the v1 column and constraint definitions against the installation marker. A future schema-changing migration must account for that marker when the installer replays earlier files. Resolve any reported discrepancy before retrying. Credentials, sessions and grants are initially empty. Staff registration creates only a pending principal. After both replacement keys are proven, the named recovery operator can activate the pair. The host gate stays closed until a physical-console administrator runs `admin-reopen-recovery` for the active case and principal. The separate local sign-in listener accepts active staff credentials.

## Local initial enrollment

The enrollment operator registers a pending staff identity. The recovery operator is a different named person, authorized separately to approve loss-of-all-keys cases. Record both assignments in the deployment's operator roster. Keep the recovery operator out of the enrollment database group. This command has no permission to issue codes, activate identities, replace keys, create sessions or recover accounts.

A database administrator provisions a **dedicated login per enrollment operator** on the Admin database. For example, after verifying the named operator, create a fresh login using the local database administration console:

~~~sql
CREATE ROLE umnia_enroll_ari LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
GRANT umnia_admin_enrollment TO umnia_enroll_ari;
~~~

Replace the example account with the designated operator's unique login. Keep it free of other memberships. On native Linux, use a matching local OS user with peer authentication on the PostgreSQL Unix socket. On Windows, use password authentication on the published Admin database loopback port; set a password privately with psql's interactive password prompt and use an access-restricted local PostgreSQL passfile. Do not use the Admin API or bootstrap login for enrollment. To withdraw authority, revoke membership in `umnia_admin_enrollment` and disable the dedicated login.

Build from `services/admin-api` with `go build -o admin-enroll ./cmd/admin-enroll` on Linux or `go build -o admin-enroll.exe ./cmd/admin-enroll` for the Windows host. Run on the physical Linux foreground text VT, or a classic visible foreground Windows console in the active physical session. Redirected streams, pseudo-terminals, remote administration and background consoles are unsupported. The host must prohibit remote viewing and console recording. The default database targets are the Linux socket at `/var/run/postgresql` port 5432 and Windows loopback at port 5433.

Use one stable UUID per person and a case reference. Retry with the same UUID and label if the result is uncertain.

~~~text
admin-enroll --operator umnia_enroll_ari --principal 8cd01b65-6379-4de1-8b15-a64467902ccf --label "Example staff" --reason "STAFF-123"
~~~

An authorized enrollment operator can also register a pending identity directly. A pending record cannot authenticate. Run `admin-enroll --check-console` by itself for a local console check without database access.

### Issue a first-enrollment code

After confirming the staff identity and pending registration, the OS administrator uses the dedicated host issuer at the physical console. The host must have its sole `normal` marker and the protected transition lock. Migration 010 stores the code digest with a ten-minute expiry. Reissuing replaces the previous unused code for this principal. The account stays pending. On the normal host, start `admin-recovery-server --initial-enrollment` with its dedicated database role and TLS configuration. Migration 011 permits one exchange for a restricted enrollment session. The tab keeps the bearer in memory. Migration 012 lets that tab register two distinct credentials and prove possession of both. The restricted session stores the pending keys separately until activation. With migration 013, staff can activate their pending account from the same tab after both proofs. Activation ends enrollment and creates no normal session. The separate local sign-in listener accepts active staff credentials.

Use the platform instructions for [Windows](../../docs/operations/admin-recovery-windows.md#issue-a-first-enrollment-code) or [Linux](../../docs/operations/admin-recovery-linux.md#issue-a-first-enrollment-code).

## Local Admin sign-in

Run `admin-recovery-server --sign-in` as the dedicated sign-in OS account after applying migrations through 018. Use the [Windows](../../docs/operations/admin-recovery-windows.md#sign-in-to-the-local-admin-account) or [Linux](../../docs/operations/admin-recovery-linux.md#sign-in-to-the-local-admin-account) instructions to provision that account. On the normal host, staff use a discoverable credential at `https://rootumnia.localhost:8443/`. Successful user verification establishes a host-only HttpOnly session cookie. Staff can view their own identity and sign out. To revoke one lost credential, staff sign in with the key they kept and complete a separate WebAuthn assertion with that same key. The database revokes the other credential and all existing sessions for this principal in one transaction. When the session key is the principal's only verified key, staff can register a replacement from the same page. Same-origin POSTs to `options`, `authorize`, `register` and `finish` under `/auth/replacement/` chain three ceremonies: an assertion with the kept key, registration of the new key and an assertion with the new key. Each challenge expires within five minutes or with the session, and at most five ceremonies may start per minute. The final proof verifies the pair, advances the authorization version and ends all sessions in one transaction. Starting a new attempt revokes a pending key left by an abandoned attempt; until then it cannot sign in. The audit actions `admin_key_replacement_registered`, `admin_key_replacement_verified`, `admin_key_replacement_abandoned` and `admin_key_replacement_proof` (failures) record no secrets. These routes return 503 while the restore gate is closed. Each step checks the restore gate after the database change, so a step can complete and still return 503; reload the page to check whether the new key is active. See the [Windows](../../docs/operations/admin-recovery-windows.md#register-a-replacement-key) or [Linux](../../docs/operations/admin-recovery-linux.md#register-a-replacement-key) steps. The existing operational probes remain on the Admin API.

## Recovery grant issuance

Before deployment, a DBA creates a named issuer login after checking the OS administrator's assignment. For example:

~~~sql
CREATE ROLE umnia_issue_ari LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
GRANT umnia_admin_grant_issuer TO umnia_issue_ari WITH INHERIT TRUE, SET FALSE;
~~~

Keep this login out of all other groups. Provision authentication according to the host guide. The recovery operator and Admin API must have no access to its credentials. Use a trusted, administrator-installed binary built from `services/admin-api` with `go build -o admin-issue-recovery ./cmd/admin-issue-recovery` (use `-o admin-issue-recovery.exe` on Windows).

After a restore, the recovery operator confirms the case and disabled principal and records a ten-minute approval. A separate OS administrator runs `admin-issue-recovery` at the physical console. Its dedicated database login can issue only after approval. The issuer checks the locked host gate and the external case file, commits the digest, and displays the grant at the console. Reapproval invalidates a previous unused grant for that principal. Browser redemption opens a ten-minute restricted session on the locked host. Registration stores two unverified replacement credentials. After proof of both keys, a recovery operator activates the principal and the OS administrator reopens the host gate at the physical console. See the deployment-specific guides below. PostgreSQL must authenticate the named recovery approver with peer authentication as the matching OS user or with SCRAM. For issuance, PostgreSQL must authenticate OS root over peer or the dedicated issuer login over SCRAM. A trust-only connection cannot authorize either step.

Operator recovery guides: [Windows Compose](../../docs/operations/admin-recovery-windows.md) and [native Linux](../../docs/operations/admin-recovery-linux.md).

## Prepare a replacement key

On the locked local recovery origin, a tab with a valid recovery bearer can send an empty same-origin POST to `/registration/options`. Send the bearer in the Authorization header. The JSON response contains WebAuthn creation options for `rootumnia.localhost`. Each request replaces the session’s previous challenge. The challenge expires within five minutes or when the recovery session expires, whichever comes first. Approval of a new grant or invalidation for another restore case discards it.

The browser acceptance fixture uses these options with separate virtual authenticators. The browser submits each credential to the same-origin POST /registration/finish. The server validates the registration and atomically consumes the current challenge when saving its public key. The recovery tab requests a separate assertion for each replacement credential, primary first. POST /proof/options selects the next credential and issues a challenge. POST /proof/finish checks the signature and consumes the matching challenge when recording verification. The normal account remains disabled, and the host restore lock stays in place.
