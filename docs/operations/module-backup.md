# Workspace module backup and recovery

Owners open **Fitur → Cadangkan atau pulihkan data**. Select a module, download its signed JSON archive and store it privately. The signature authenticates the archive. The archive content is readable and requires protected storage. Core and whole-business backups include customer contacts. Rental, stock and finance backups exclude private contacts. A rental backup includes its customer and catalog dependencies. Finance includes rental dependencies. Account credentials, staff rights, entitlements and audit history remain under host recovery procedures.

To restore, select the same workspace and scope, choose the file and preview differences. Existing equal records are skipped. Later records are retained. Review record references if the preview shows a conflict. Restore commits only the reviewed missing records, in one transaction. A changed preview requires another confirmation. Current limits are 10,000 rows and 5 MiB of snapshot data, with an 8 MiB upload limit. An incompatible schema or capacity limit stops the operation without a partial backup.

## Owner checkpoints before corrections

In **Fitur → Cadangkan atau pulihkan data**, select **Semua data usaha**. Enter a short, non-sensitive label in **Nama Titik Aman** and click **Unduh Titik Aman**. Verify the download completed and store it privately before correcting records. The label appears only in the local filename. The file contains the original signed `all.data` archive and remains subject to the limits above. It cannot replace a host disaster-recovery backup or undo a payment.

To review a checkpoint, select the same business and **Semua data usaha**, choose the original JSON file and click **Periksa isi cadangan**. Check the scope and WIB creation time displayed after server validation. Do not rely on a filename for either. Resolve any conflicts before proceeding. Only missing records can be restored after explicit confirmation.

## Operator configuration

Apply business migrations through 042. Use a dedicated PostgreSQL login named `umnia_workspace_archive` created by that migration. Enable LOGIN and assign a unique random SCRAM credential using a trusted local PostgreSQL admin session. Require SCRAM in pg_hba.conf for this login on all allowed connections and restrict access to the business database. Keep its existing limited privileges. The Business API validates the effective database role.

Provide the following secrets to the Business API service through the deployment secret store.

- `UMNIA_WORKSPACE_BACKUP_DATABASE_URL` connects the dedicated archive login to the same business database as the API.
- `UMNIA_WORKSPACE_BACKUP_KEY` contains exactly 32 random bytes encoded with standard padded Base64. Generate it once per installation and keep a protected recovery copy outside PostgreSQL. Replacing it invalidates archives signed with the old key.

Windows Compose forwards both environment settings to the business service. On Linux supply them through the service manager's protected environment file and restart the business API. Verify with an owner account by exporting and previewing the archive. Test an actual recovery in a disposable business database.
