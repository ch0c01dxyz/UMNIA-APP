# Local Admin console

Open https://rootumnia.localhost:8443/ in normal sign-in mode and choose **Buka konsol Admin** after authentication. The host recovery screen replaces sign-in while locked. Never issue codes through the browser.

The host panel shows the latest restore case, recorded activations for that case, pending account recoveries and the last 100 audit events. The separate **Cadangan & pemulihan** view shows local business backup reports when configured. Administrator enrollment, database role membership and physical approval remain separate. Directory names only label existing recovery logins. Removing a label does not revoke that login.

Under **Akses & kunci**, select **Periksa lagi** to count other live sessions of the same account. Confirm **Akhiri semua sesi lain** to revoke all such sessions at execution time. The current session remains valid. Tabs sharing its cookie stay signed in. Other accounts are unaffected. A successful revocation appears in the host audit.

## Recovery operator permissions

Under **Admin dan operator → Izin operator pemulihan**, an authenticated Admin can pause or resume new single-account lost-key approvals by an existing recovery login. The console does not create PostgreSQL roles, change host-wide restore rights, cancel prior approvals or issue codes. Pause does not replace offboarding a database login.

Before pausing, independently verify that the alternate operator can sign in from the host. The database checks membership, effective privileges, login validity and configured connection limits. It cannot verify staff availability, credentials or host authentication rules. The last eligible operator cannot be paused in the console. The audit identifies both the acting Admin and the operator login. A renamed or recreated paused role requires host administrator reconciliation before resuming.

## Temporary Admin suspension

Open **Admin dan operator → Akun Admin → Kelola**. Verify the permanent ID before editing a display name or blocking access. Only another active Admin can be managed. The account name used for sign-in is unchanged. The audit shows current display names and stable actor and target IDs.

Blocking revokes sessions and invalidates outstanding enrollment requests made by that Admin. Unblocking requires fresh authentication and does not revive old sessions or requests. A block retains the registered credentials. Use the physical recovery procedure for lost keys. When recovery disables the account, it retires the temporary block and the password profile. Only the separate recovery process can activate that identity again. Pending and recovery accounts cannot be enabled through this menu.

## Enrollment requests

The **Admin dan operator** form prepares a request for an Admin with a local password and a single YubiKey. Follow the [Windows](../operations/admin-recovery-windows.md#review-a-local-admin-request) or [Linux](../operations/admin-recovery-linux.md#review-a-local-admin-request) operator procedure. Editing, cancellation and acceptance are limited to live requests. A restore or a change to the requester's authorization version invalidates outstanding requests. The browser cannot issue a grant.

## Managed AI policy

Business API reads `umnia-ai-policy.json` for each managed chat and simulation request. The Admin listener writes only the enabled flag, local URL and model. Keep the router key and host in Business API configuration. This does not change BYOK.

### One-time host configuration

1. Create a dedicated absolute local directory outside all application, secret, backup and recovery directories. Use one sign-in listener as the sole writer. Never mount the Admin state directory. Business API needs read-only access.
2. **Windows Compose** — for example use `C:\ProgramData\UMNIA\ManagedAI`. Give the sign-in service account Modify and the Docker host reader Read with inherited permissions. Set `UMNIA_AI_POLICY_DIR` in both the sign-in listener and Compose environments. Include `-f deploy/windows/compose.ai-policy.yml` after the existing Compose files. The overlay mounts the directory read-only at `/run/umnia-ai` and sets the consumer path.
3. **Linux native** — set `UMNIA_AI_POLICY_DIR=/var/lib/umnia/managed-ai` for the sign-in listener. Make that directory owned by its service user with a dedicated reader group shared with Business API and mode `2750`. Files are created with mode `0640`. Allow writes only there if the unit uses ProtectSystem. Set `UMNIA_AI_POLICY_FILE=/var/lib/umnia/managed-ai/umnia-ai-policy.json` for Business API.
4. Restart the listener after environment changes. In **AI Sandbox & router**, review and save the policy before enabling the consumer path. Restart or recreate Business API once to pick up its environment. Test a managed request in a QA business. Subsequent policy saves require no restart.

### Status and recovery

**Belum sinkron** means the file is missing, unreadable or different. An older enabled policy can still be in effect after a failed write or database restore. Check directory permissions, review the saved model and save again. A matching file confirms publication only. It cannot verify the consumer mount, API key or inference. Missing or invalid configured files disable managed calls. Removing the consumer variable reverts to environment settings. Without a publisher directory, use the manual download and install it in the protected directory.

## Business reports

Sign in as **Admin utama**. Select **Analytics** or **Pembayaran & Pemasukan** and choose today, 7, 30 or 90 days. The period starts at midnight in Jakarta on the first day and includes today up to the report time.

- **Analytics → Pemakaian AI** ranks up to ten service and model combinations. Use **Lihat tren harian** for daily requests. Compare `reported` with `requests` before interpreting token totals. Zero reports mean token usage is unknown. A partial count covers only requests with complete token data. A business active on multiple days counts once in the period total.
- **Pembayaran & Pemasukan** shows platform subscription receipts. A free plan can add a receipt without increasing revenue. Only positive amounts enter the top ten paid module rankings. To reconcile revenue, sum all receipt pages for the same period. Rental payments collected by a business are separate.
- **Langganan yang masih berlaku** shows the position at the report time, even for subscriptions purchased before the selected period. Rows combine renewals for each owner, business and module. The active and expiring counters each count distinct owners. An owner with two modules expiring within seven days adds one to each counter and can have two rows. Check the earliest expiry first.

### Read the report API

Send each body to `POST /auth/console/manage` with the local Admin session cookie and its `X-CSRF-Token` header. First request the summary.

```json
{"action":"analytics","days":30}
```

Use the returned `as_of` timestamp unchanged in place of `<as_of>` in both requests. Keep the same period. The summary expects a number and the store payload expects strings.

```json
{"action":"store","payload":{"kind":"income","days":"30","page":"1","as_of":"<as_of>"}}
```

```json
{"action":"store","payload":{"kind":"subscriptions","days":"30","page":"1","as_of":"<as_of>"}}
```

Read up to ten entries in `records` per page. While `more` is true, increment `page` for that report only. Read `subscriptions.active`, `subscriptions.expiring` and `subscriptions.sales` once per report. They repeat on each page. If the timestamp is over 24 hours old or the period changes, request a new summary and restart both lists at page one.

## Verification

Disposable Compose PostgreSQL 16 with repeat migration and SCRAM sign-in fixtures, Go Admin tests, focused Business API router tests and Chromium with synthetic API responses. The browser test covers fourteen sections at 320, 390, 768 and 1366 pixels in both themes. A physical key and the pilot configuration are outside this check.
