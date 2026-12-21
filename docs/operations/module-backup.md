# Workspace module backup and recovery

Owners open **Fitur → Cadangkan atau pulihkan data**. Select a module, download its signed JSON archive and store it privately. The signature authenticates the archive. The archive content is readable and requires protected storage. Core and whole-business backups include customer contacts. Rental, stock and finance backups exclude private contacts. A rental backup includes its customer and catalog dependencies. Finance includes rental dependencies. Account credentials, staff rights, entitlements and audit history remain under host recovery procedures.

To restore, select the same workspace and scope, choose the file and preview differences. Existing equal records are skipped. Later records are retained. Review record references if the preview shows a conflict. Restore commits only the reviewed missing records, in one transaction. A changed preview requires another confirmation. Current limits are 10,000 rows and 5 MiB of snapshot data, with an 8 MiB upload limit. An incompatible schema or capacity limit stops the operation without a partial backup.

## Owner checkpoints before corrections

In **Fitur → Cadangkan atau pulihkan data**, select **Semua data usaha**. Enter a short, non-sensitive label in **Nama Titik Aman** and click **Unduh Titik Aman**. Verify the download completed and store it privately before correcting records. The label appears only in the local filename. The file contains the original signed `all.data` archive and remains subject to the limits above. It cannot replace a host disaster-recovery backup or undo a payment.

To review a checkpoint, select the same business and **Semua data usaha**, choose the original JSON file and click **Periksa isi cadangan**. Check the scope and WIB creation time displayed after server validation. Do not rely on a filename for either. Resolve any conflicts before proceeding. Only missing records can be restored after explicit confirmation.

A rental-only archive omits payment history. Once a payment has been proposed for a rental, even if it is pending or was later reversed, restoring a missing damage assessment or fixed late fee can change the bill. This also applies to set and receipt records used to calculate that fee. Use a matching **Semua data usaha** or **Keuangan sederhana** archive to review payments and fees together. A conflict blocks the entire restore. Component returns must agree with the rental status even when late fees are disabled.

## Optional payment correction evidence

In **Pembayaran → Usulan pembalikan menunggu persetujuan → Bukti koreksi**, the proposer can preview a PNG or JPEG up to 4 MiB, enlarge it and save one image before approval. Remove unnecessary personal information first. The normalized PNG is at most 512 × 512 pixels and 128 KiB. It cannot be replaced. Only the proposer and owner with continuing business management and viewing rights can read the image in active Finance. Approval is independent. Evidence remains available under **Pembalikan yang sudah dicatat**.

Finance and whole-business archives contain the recovery images. Protect the readable JSON accordingly. The existing 5 MiB limit includes Base64 image data. Even 30 maximum-size images plus metadata exceed the limit. Keep encrypted host backups running. Use the host recovery procedure when a snapshot is too large. Evidence follows the payment history with no automatic purge, including after module deactivation.

Create a private RustFS bucket named `umnia-evidence`, with no public access or expiration. Use a separate installation account limited to GetObject and PutObject on this bucket's objects. Never supply storage administrator credentials to the API. Verify that a second PUT with `If-None-Match: *` returns 412 on a disposable object. Set `UMNIA_EVIDENCE_ENDPOINT` (HTTPS origin without a path, or the isolated development endpoint `http://rustfs:9000` or `http://127.0.0.1:9000`), `UMNIA_EVIDENCE_KEY` and `UMNIA_EVIDENCE_SECRET` in the protected Business API environment. Restart the service. With these variables absent, new uploads are disabled. Payments continue to work.

After restoring the database or a signed archive, open each affected **Bukti koreksi**. Reading checks the object hash without uploading anything. If an object is missing or storage was offline, verify the displayed recovery image and select **Kirim ulang salinan**. Confirm both copies match. A storage service that denies missing-object lookups may report offline. If the hashes differ, preserve both copies and request operator investigation. Never delete or overwrite the object to silence a warning. This repair does not modify payments.

## Operator configuration

Apply business migrations through 046. Both Finance editions use the same transaction data. Subscription receipts, edition changes and credit belong to the host database backup and are never rolled back by a module restore. Migration 045 lets the archive login run the existing component status check with its own owner-scoped permissions. Use a dedicated PostgreSQL login named `umnia_workspace_archive` created by migration 030. Enable LOGIN and assign a unique random SCRAM credential using a trusted local PostgreSQL admin session. Require SCRAM in pg_hba.conf for this login on all allowed connections and restrict access to the business database. Keep its existing limited privileges. The Business API validates the effective database role.

Provide the following secrets to the Business API service through the deployment secret store.

- `UMNIA_WORKSPACE_BACKUP_DATABASE_URL` connects the dedicated archive login to the same business database as the API.
- `UMNIA_WORKSPACE_BACKUP_KEY` contains exactly 32 random bytes encoded with standard padded Base64. Generate it once per installation and keep a protected recovery copy outside PostgreSQL. Replacing it invalidates archives signed with the old key.

Windows Compose forwards both environment settings to the business service. On Linux supply them through the service manager's protected environment file and restart the business API. Verify with an owner account by exporting and previewing the archive. Test an actual recovery in a disposable business database.
