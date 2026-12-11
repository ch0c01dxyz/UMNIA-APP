# Manual Admin recovery PIN on the Linux acceptance VM

The two QA binaries use the Linux build tag `umnia_vm_pin` and a link-time SHA-256 pin for the machine ID file on the Hyper-V guest `umnia-acc`. Normal builds use the standard recovery grant. Enrollment, sign-in and WebAuthn key proof follow the existing procedures.

## Operator procedure

1. Verify the restore case and disabled staff identity, then obtain recovery operator approval for that identity. Prepare one identity at a time.
2. Open the local recovery page at `https://rootumnia.localhost:8443/` and wait for **Permintaan siap**. Keep this tab open.
3. On the active VM console, run the recovery issuer (`op4` in the acceptance environment) once. Type the two groups of four digits into that tab and choose **Tukar kode**. Leading zeroes matter. The space between groups is optional.
4. The PIN expires ten minutes after issuance. Five incorrect PIN submissions in the bound tab invalidate it. A fresh approval invalidates the previous request. After an expired PIN, a closed tab or a failed display, obtain fresh approval, prepare the intended tab again, and issue a fresh PIN.
5. Complete the existing primary and spare key proofs, activation and local-console reopening procedure. Record the outcome and case ID. Keep the PIN on the local console and recovery page.

## Installation scope

Install `install.sql` manually in the native guest's `umnia_admin` database after applying the ordinary Admin migrations. It is outside their discovery path. The root-owned HMAC key is 32 random bytes in `/etc/umnia/vm-recovery-pin.key` with mode `0440` and group `umnia_admin_redeemer`. Keep it outside database backups. Only the recovery issuer and recovery-mode listener use the tagged binaries. Build both with the same Linux guest pin:

```sh
# From services/admin-api, with guest_hash set to the sha256sum of the guest /etc/machine-id file
flags="-X github.com/ch0c01dxyz/umnia/services/admin-api/internal/vmpin.machineIDHash=$guest_hash"
go build -tags umnia_vm_pin -ldflags "$flags" -o admin-issue-recovery-vm ./cmd/admin-issue-recovery
go build -tags umnia_vm_pin -ldflags "$flags" -o admin-recovery-server-vm ./cmd/admin-recovery-server
```

For rollback, stop the recovery listener, restore its original systemd executable and the saved standard issuer executable, and reload systemd. Obtain fresh approval before restarting a recovery ceremony.
