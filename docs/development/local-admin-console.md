# Local Admin console

Open https://rootumnia.localhost:8443/ in normal sign-in mode and choose **Buka konsol Admin** after authentication. The host recovery screen replaces sign-in while locked. Never issue codes through the browser.

The host panel shows the latest restore case, recorded activations for that case, pending account recoveries and the last 100 audit events. It does not monitor backup jobs. Administrator enrollment, database role membership and physical approval remain separate. Directory names only label existing recovery logins. Removing a label does not revoke that login.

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

1. Choose the router port and model in **AI Sandbox & router**. Save and download the policy. The download contains only enabled, base_url and model.
2. Review the file and install it atomically in a host-controlled directory readable but not writable by Business API. For Compose mount the directory read-only and use the container path. Set UMNIA_AI_POLICY_FILE to the absolute file path in the service environment. Restart the service when changing its environment.
3. Keep UMNIA_AI_ROUTER_KEY and UMNIA_AI_ROUTER_HOST in the existing service configuration. The host remains 127.0.0.1 or host.docker.internal. The file selects port 20127 or 20128. No connection to Admin DB is needed.
4. Check a managed Sandbox request in an authorized test business. A disabled, missing or malformed configured policy prevents managed calls. Without the variable the existing environment settings apply. To roll back, replace the policy with the prior approved file.

## Verification

Disposable Compose PostgreSQL 16 with repeat migration and SCRAM sign-in fixtures, Go Admin tests, focused Business API router tests and Chromium with synthetic API responses. The browser test covers seven sections at 320, 390, 768 and 1366 pixels in both themes. A physical key and the pilot configuration are outside this check.
