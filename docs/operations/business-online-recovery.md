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

## QA evidence

On 13 December 2026 the Windows Compose drill downloaded the encrypted release asset from GitHub, checked it against its local receipt, decrypted it locally and restored it into a fresh database. All 37 user tables matched the source by row count and row-content digest (3,406 rows). Download, verification, decryption and database restoration took 3.15 seconds for the 453,298-byte ciphertext. This measures a small QA archive with existing PostgreSQL roles on the same cluster. Linux instructions have not yet been exercised for this drill.
