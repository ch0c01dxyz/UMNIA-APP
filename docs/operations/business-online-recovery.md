# Encrypted online business database recovery

The business recovery drill uses a private GitHub release as its off-host source. Run the backup on the database host and restore into a new database. The workflow uploads only an age-encrypted custom PostgreSQL dump. PostgreSQL streams its output directly to age. Each backup has a separate tag. The local receipt binds its ciphertext digest to its repository. Keep the identity and receipts in private local storage outside the checkout. Copy this directory to protected offline media if recovery after loss of the host is needed.

## Windows Compose

Install Python 3.11+, age (including age-keygen), GitHub CLI and Docker. Authenticate gh with access to the private backup repository. Create the key once, using a directory restricted to the operator and SYSTEM. The tested pilot host already has its identity in this directory.

~~~powershell
$vault = Join-Path $env:LOCALAPPDATA 'UMNIA/BusinessOnlineRecovery'
New-Item -ItemType Directory -Force $vault | Out-Null
$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
icacls $vault /inheritance:r /grant:r "*${sid}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F'
if ($LASTEXITCODE) { throw 'Failed to protect backup directory' }
$key = Join-Path $vault identity.txt
if (!(Test-Path -LiteralPath $key)) { age-keygen -o $key }
~~~

Run from the application checkout. Set the PostgreSQL container, database and login for the intended business installation. The example uses disposable QA data. If age was installed only inside the local vault on the pilot machine, add the folder containing age.exe and age-keygen.exe to this shell's PATH.

~~~powershell
$options = @('--repo','ch0c01dxyz/umnia-business-backups','--container','qa-ci66-pg-focused','--user','postgres','--identity',$key)
$tag = python scripts/business_online_backup.py backup @options --database umnia_e2e
if ($LASTEXITCODE) { throw 'Backup did not complete' }
python scripts/business_online_backup.py restore @options --database qa_recovery_check --tag $tag
~~~

## Native Linux

Install Python 3.11+, age, gh and PostgreSQL client utilities compatible with the source server. Use the authorized OS account and normal PostgreSQL authentication. The restore login must be able to create a database and restore ownership and grants. Required PostgreSQL roles and extensions must already exist on the target cluster.

~~~bash
vault="$HOME/.local/share/umnia/business-online-recovery"
install -d -m 700 "$vault"
umask 077
test -f "$vault/identity.txt" || age-keygen -o "$vault/identity.txt"
options=(--repo ch0c01dxyz/umnia-business-backups --user postgres --identity "$vault/identity.txt")
tag=$(python3 scripts/business_online_backup.py backup "${options[@]}" --database umnia_e2e) || exit 1
python3 scripts/business_online_backup.py restore "${options[@]}" --database qa_recovery_check --tag "$tag"
~~~

To restore an earlier backup, use the tag from its local JSON receipt. Use a fresh database name for each restore. Compare restored records with the expected business data before switching an application to the new database. A failed PostgreSQL restore can leave an empty destination database for inspection. Application activation and operator-managed secrets are separate recovery steps.

This is an on-demand logical backup at the dump snapshot time. Later transactions require a later backup or a separate WAL recovery procedure. Restoring individual modules into a live workspace follows the [module backup guide](module-backup.md).

## Verify access before cutover

Update any scheduled copy of `business_online_backup.py` before enabling the module status API. Its logical dump excludes data from `umnia_management.module_keys`. An unfiltered dump or physical backup can retain previously revoked access. On a restored database, while traffic is stopped, apply the management installation if used and verify `SELECT count(*) FROM umnia_management.module_keys` returns zero. If keys remain, remove the grants on the isolated restore target before opening traffic. Preserve the audit history. Owners can issue fresh keys after cutover.

1. Prepare a fresh, isolated target with the approved role provisioning for its platform. On Windows, start the business database with [the Compose configuration](../../deploy/windows/compose.yml) and its [first-start role script](../../deploy/windows/initdb/01-runtime-roles.sh) on an empty volume. Use dedicated target credentials, an isolated project and a free loopback port. Check the additional archive, module and broker roles against the source inventory before restoring. A logical database dump does not recreate cluster roles or their attributes.
2. Verify the receipt source and restore into a new database. Compare the migration markers with the intended application version. Apply any missing migrations in order to the isolated target. Keep the application offline during this check.
3. Run this read-only probe as the authorized target bootstrap operator in the restored database. The two test identifiers must be absent. Expect two false values. Stop on any error, including a permission error from a function owner. Check the target's approved role setup before retrying. Never give the application account superuser or row-security bypass privileges.

~~~sql
BEGIN READ ONLY;
SET LOCAL ROLE umnia_business;
SELECT app.is_member('00000000-0000-4000-8000-000000000000',
                     '00000000-0000-4000-8000-000000000000') AS member,
       app.has_permission('00000000-0000-4000-8000-000000000000',
                          '00000000-0000-4000-8000-000000000000',
                          'view_workspace') AS permitted;
ROLLBACK;
~~~

4. For a populated database with the management extension installed, run [the restored access check](../../services/business-api/operations/verify_restored_access.sql) from the repository root. Use a fresh psql session as the target bootstrap operator. The script uses a read-only transaction and checks every business. Compare the reported count with the snapshot. Stop on any failure and investigate inactive owners, role provisioning, row security, invalid database objects or restored API grants. Keep traffic off the target until resolved.

~~~powershell
Get-Content -Raw services/business-api/operations/verify_restored_access.sql |
    docker exec -i $targetContainer psql -X -v ON_ERROR_STOP=1 -U $targetBootstrap -d $restoredDatabase
if ($LASTEXITCODE) { throw 'Restored access verification failed' }
~~~

~~~bash
psql -X -v ON_ERROR_STOP=1 -U "$target_bootstrap" -d "$restored_database" \
  -f services/business-api/operations/verify_restored_access.sql
~~~

5. Sign in to the isolated application with QA identities. Check that an owner and manager can read and update a synthetic customer contact, a cashier can see the customer without the contact, and an unrelated account cannot access either record. Compare business, payment and audit counts with the expected snapshot. Check a known payment and the latest transactions against independently retained records before authorizing cutover.

## Apply the retention period from the local Admin panel

A locally enrolled Admin sets the period under **Cadangan online → Atur masa simpan cadangan**. The initial value is 7 days. The runner reads the current policy from the local Admin database when retention is requested. Provision a dedicated login on that database after migration 023, using the normal protected password setup. Grant it membership in `umnia_backup_policy_reader`. The login only needs to connect and call `admin_backup_policy.retention_days()`. Keep its password in the PostgreSQL password file available to the account running the Admin-side psql command.

On Windows Compose, use the name of the **Admin PostgreSQL container** for the policy lookup. The business database options remain the ones used for backup.

~~~powershell
$policy = @('--admin-user','umnia_backup_reader','--admin-container','YOUR_ADMIN_POSTGRES_CONTAINER')
python scripts/business_online_backup.py preview-retention @options --database umnia_e2e @policy
python scripts/business_online_backup.py backup @options --database umnia_e2e @policy --apply-retention
~~~

On native Linux, select the loopback port of the Admin PostgreSQL installation.

~~~bash
policy=(--admin-user umnia_backup_reader --admin-port YOUR_ADMIN_POSTGRES_PORT)
python3 scripts/business_online_backup.py preview-retention "${options[@]}" --database umnia_e2e "${policy[@]}"
python3 scripts/business_online_backup.py backup "${options[@]}" --database umnia_e2e "${policy[@]}" --apply-retention
~~~

The preview is read-only. Use the second command in the existing backup job to apply retention after a new encrypted dump is verified. Cleanup targets expired encrypted dump assets with matching local receipts for that backup source. Release records, local keys, receipts, legacy archives, physical base backups and WAL remain available. A shorter period can make more assets eligible on the next successful run.

## QA evidence

### Pilot recovery after PR #136, 23 December 2026

The Windows pilot backup task ran on demand at 07:19 WIB with seven-day retention. Download from the private release, receipt verification, local decryption and PostgreSQL restore took 3.88 seconds on the first attempt. This excludes cluster preparation, validation and cutover. The target used PostgreSQL 16 on temporary storage with external networking disabled.

- At migration 046, row counts and ordered content checksums matched for 58 tables and nine views across the public and management schemas, including six businesses, eight payments and 93 audit events. Replaying management SQL preserved all 66 relations checked separately from the migration table.
- The application role passed owner and unrelated-account checks for six businesses. On the disposable copy, 30 HTTP requests exercised sign-in, invitations, customer contact access for four account types, key issuance and revocation. A second restore matched the same 67 relations. The read-only script rejected eight isolated test changes covering login, grants, constraints, row security and cross-business data visibility. Each change was rolled back.
- The source contained no module keys, correction photos or paid subscription receipts. A separate synthetic logical restore during PR #136 retained five businesses and 20 audit events while omitting one API grant. No production cutover or physical disaster recovery was exercised.

On 13 December 2026 the Windows Compose drill downloaded the encrypted release asset from GitHub, checked it against its local receipt, decrypted it locally and restored it into a fresh database. All 37 user tables matched the source by row count and row-content digest (3,406 rows). Download, verification, decryption and database restoration took 3.15 seconds for the 453,298-byte ciphertext. This measures a small QA archive with existing PostgreSQL roles on the same cluster. The native PostgreSQL restore on Ubuntu is recorded below.


### Windows pilot recovery and access checks, 20 December 2026

The 02:00 WIB receipt matched the scheduled pilot database. The first isolated restore took 3.10 seconds. The rows loaded, but assigning only placeholder role names left the owner of the membership helper without permission to read memberships. The access probe exposed this failure.

A second PostgreSQL 16 Compose cluster used the standard first-start role script, a temporary data volume and no container network. Download, receipt verification, local decryption and restore took 5.28 seconds, excluding cluster preparation and migrations. The snapshot ended at migration 039, before 040 and 041 reached the pilot. Both migrations applied to the copy. Counts remained at six businesses, eight payments and 93 audit events. No invalid indexes or unvalidated constraints were found. The two new tables started empty. This drill does not verify recovery of contacts or collection notes created after the snapshot.

Direct SQL tests under the application role verified owner and manager visibility, manager updates, cashier contact denial for reads and writes, and unrelated-account denial. These six checks passed on 041 and after applying 042 twice in a rolled-back transaction. The tests used temporary contact data. They did not exercise browser sign-in against the restored database.

The manual pilot health probe returned seven successful checks. The broker privilege probe was read-only on the pilot. An analytics request ran on the restored copy because it writes audit events. The broker and health scheduled tasks remained disabled. The encrypted backup task remained scheduled. No application was switched to the restored database.

### Pilot recovery after migration 042, 20 December 2026

The scheduled job was also run manually at 18:25 WIB against the local pilot. The next scheduled backup remained at 02:00 WIB. Downloading the new private release, checking its receipt, decrypting locally and restoring into an isolated PostgreSQL 16 database took 3.48 seconds. This excludes cluster setup, validation, sign-in and service cutover.

- The restored migration marker was 042. All indexes were valid and constraints validated. The comparison covered 33 tables and views, including six businesses, eight payments, four agreed prices, one deposit movement and 93 audit events. Counts and ordered row checksums matched the source. This does not establish a production recovery target or continuous recovery between scheduled backups.
- Contacts and collection notes were empty on the source. Only on the disconnected temporary copy, add synthetic contacts and scheduled follow-ups for existing contracts, then dump and restore again to a second scratch database. The owner could read the expected contacts, notes and dates in the selected business. A cashier with active membership could read neither private dataset. The temporary cluster was removed. These synthetic rows were never uploaded.

### Native PostgreSQL and point-in-time recovery

On 13 December 2026 a second drill downloaded the same private GitHub asset and verified its SHA-256 against the Windows operator's local receipt. The operator host decrypted the stream and sent it over host-key-verified SSH directly to PostgreSQL 16.16 on the Ubuntu 24.04 QA VM. The age identity stayed on Windows. This exercises a native Linux database destination; the standalone Linux key-management and GitHub CLI setup above was not exercised.

The drill created a disposable PostgreSQL cluster with a private Unix socket and no TCP listener. It provisioned role names without login privileges for restoring database ownership and grants. The restore of 37 business tables (3,406 rows) took 1.66 seconds from decryption to completion of pg_restore. Download, cluster setup and verification are outside that timing.

To test PostgreSQL point-in-time recovery, the drill took a physical base backup, committed a QA marker, created a named WAL restore point, then committed a second marker. After archiving WAL it stopped the original disposable cluster and recovered the base backup through the named point. The first marker was present and the later marker absent. Row counts and row-content digests for all 37 business tables matched the values recorded before the exercise. Both temporary clusters and their WAL were removed.

The GitHub archive contains a logical snapshot. The base backup and WAL used for point-in-time recovery were generated locally for this drill. Production WAL archiving, retention and off-host recovery of WAL remain separate release work.


### Off-host base backup and WAL drill

A follow-up test on 13 December 2026 encrypted the disposable business cluster's physical base backup and archived WAL together. The private GitHub release holds one 8,236,619-byte age asset. The operator retained the ciphertext digest and decryption identity on Windows.

After publication the drill removed the Windows upload copy and moved both original Linux backup directories out of the recovery paths. It downloaded the release, checked the digest, decrypted over pinned SSH, and started the restored base with the downloaded WAL. Recovery to the named point retained the earlier marker and excluded the later one. The contents of all 37 business tables matched the pre-drill snapshot. Download through final verification took 9.06 seconds. The disposable cluster had no application traffic.

This verifies a complete off-host QA recovery set for one cutoff. Continuous WAL uploads, retention windows and production-volume timings are still open. Retain a base backup together with its required WAL until its entire recovery window has expired and another recoverable set covers the required period.

### Larger synthetic recovery measurement

The same drill on 13 December 2026 also ran with 10,000 additional customers and 100,000 additional draft rental contracts created only in the disposable Linux QA cluster. The resulting 37 business tables contained 113,406 rows. Downloading the 45,754,891-byte encrypted physical backup and WAL from the private release, checking its digest, decrypting, recovering to the named point, and verifying all table contents took 20.88 seconds. The earlier marker was present and the later one absent. The small QA set took 9.06 seconds with the same timing boundaries. Both are single-run measurements without concurrent traffic. Initial cluster provisioning, backup generation, and application restart are outside the measured interval.

### Shipping completed WAL while the source is running

The 13 December 2026 QA drill uploaded an encrypted base backup, then ran a polling uploader while the disposable Linux cluster continued accepting writes. A deliberately unreachable HTTPS proxy caused an actual upload attempt to fail. The queued ciphertext remained on the operator host. The test committed a second marker while delivery was interrupted, restored connectivity, and verified the GitHub SHA-256 digest of each uploaded asset against the local encrypted file. The completed private release contained the base backup and four encrypted WAL segments.

After stopping the source, the test moved the original base backup and WAL directories aside. A fresh download supplied the recovery files. Recovery to the named point kept the earlier marker, excluded the later marker, and preserved all 37 business table digests (3,406 rows). The age identity stayed on the operator host.

This was a short QA run with forced WAL switches and a simulated connectivity interruption. Production scheduling, crash-safe queue management, disk-space monitoring and a retention window still require deployment decisions. The operator should choose the recovery window before enabling any deletion of backup sets.

## Local Admin history

Use one dedicated, absolute status directory per business installation, separate from the vault, the repository and the AI policy. Only the backup operator writes it. Give the sign-in service read and traverse permissions, including read access to newly created reports. On Linux use a shared reader group, a setgid directory with mode 2750 and a writer umask of 0027. Keep the private identity and receipts inaccessible to Admin. Serialize backup and restore runs for the same installation.

Set `UMNIA_BACKUP_STATUS_DIR` to this directory in the local sign-in service and restart it. Pass the same directory as `--status-dir` to the runner on backup and restore. For scheduled backups also supply `--next-run` with the next scheduled ISO 8601 timestamp including its offset. For example, in the Windows scheduled task wrapper, append these arguments to the existing backup command.

~~~powershell
$next = (Get-ScheduledTaskInfo -TaskName 'UMNIA-Pilot-EncryptedBackup').NextRunTime
$reportOptions = @('--status-dir', $statusDirectory)
if ($next -gt (Get-Date)) { $reportOptions += @('--next-run', $next.ToString('o')) }
# Append @reportOptions to the existing backup invocation. For restore pass only --status-dir.
~~~

The writer atomically replaces `history.json` with up to 20 completion events. Open **Cadangan & pemulihan** and select **Muat ulang**. The next run is the most recently supplied schedule. Manual runs without a schedule preserve it. Missing or overdue times require checking the scheduler. Interrupted runs and jobs that never started may leave no event. Preview does not change history. Archive verification checks the encrypted stream and dump readability. A successful restore means the runner restored into a new database. Separately compare restored records before any switchover. History is not a list of currently downloadable assets.
