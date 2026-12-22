# Windows pilot health report

Run `scripts/Publish-UmniaHealth.ps1` in PowerShell 7.4 or newer under the Windows pilot operator with local Docker Desktop access. Give the operator write permission on a dedicated local report folder. Give the sign-in account only read and traverse access, inherited by newly created reports. Keep the folder separate from the backup vault and AI policy. The Windows pilot uses manual broker and health checks. Leave both autostart tasks disabled. Run commands from an existing operator terminal to avoid recurring PowerShell windows.

~~~powershell
pwsh -NoProfile -NonInteractive -File .\scripts\Publish-UmniaHealth.ps1 -StatusDirectory "$env:LOCALAPPDATA\UMNIA\PilotBackupStatus"
~~~

The command above refreshes the Admin report once. For a **read-only check** that leaves the existing report untouched, use the following command from the project root. It probes the live services, reads backup metadata and checks scheduled task states and broker process count. It does not start any service.

~~~powershell
pwsh -NoProfile -NonInteractive -File .\scripts\Test-UmniaPilotReadiness.ps1
$LASTEXITCODE
~~~

Exit code 0 means the selected checks passed. Exit code 1 means at least one check needs attention. Inspect the JSON `failed` array. Exit code 2 means the check could not complete. Inspect permissions, status directory and report format. Use `-StatusDirectory` for a custom directory.

| Failed check | Operator action |
| --- | --- |
| `web`, `api`, `business_db`, `admin_db` | Verify Docker Desktop and the intended Compose services. Check a failed API against the database migration level before accepting traffic. |
| `evidence_store` | Check the private RustFS container and its shared network with the Business API before accepting correction images. |
| `disk` | The volume containing the report has under 10% available. Free at least `disk_shortfall_bytes` on that volume and run the check again. Moving the project to another drive does not move the report or the Docker disk. Review host and Docker storage. Preserve the backup vault, volumes and recovery keys. |
| `ai_policy`, `ai_catalog` | Verify the saved local AI policy and, when enabled, the router and selected model. |
| `backup_verified`, `backup_fresh`, `backup_schedule`, `backup_enabled` | Check the newest backup event and the encrypted backup task. The pilot expects a verified backup within 25 hours and a future scheduled run within 25 hours. An intervening restore cannot replace this evidence. A retention failure requires review even when an archive exists. Follow [online recovery](business-online-recovery.md) before any recovery operation. |
| `broker_manual`, `health_manual` | Check that the two pilot tasks exist and stay disabled. Keep the encrypted backup task separate and enabled. |
| `broker_count_ok` | Check visible Python workers. The manual pilot allows zero or one. Add `-RequireBroker` for an Admin session that needs exactly one. A process count cannot verify permissions, queue identity, or request completion. |

### Start and stop the management worker manually

Use the [broker setup](local-management-broker.md) and its dedicated operator account. Confirm the pilot queue has no worker, no pending submissions and no other supervisor. In an existing terminal, replace the example queue, database alias and container with the installed values.

~~~powershell
python -I .\scripts\umnia_management_broker.py --directory C:\UMNIA\Management --database business --container business-db --user umnia_broker_pilot
~~~

Keep this foreground command running while using Admin. In another existing terminal rerun the readiness command with `-RequireBroker`. Check the intended installation and audit trail before submitting changes. Stop submissions and let requests finish before pressing Ctrl+C in the worker terminal. After a timeout inspect receipts and audit history before retrying. Do not create a recurring launcher.

The publisher atomically replaces `health.json` and timestamps completion in UTC. A false result can indicate a timeout. A missing or stale file in manual mode requires running the publication command again. The disk figures cover the host volume containing the report, in bytes. Docker virtual disk usage can differ.

The read-only check also calls the RustFS readiness endpoint at `http://127.0.0.1:9000/minio/health/ready` from the Business API container. This pilot uses a shared network namespace. Only HTTP 200 passes. This check reads no objects and does not verify bucket permissions or the integrity of individual photos. The published Admin report keeps its existing fields.

The web probe checks the UMNIA title on port 18743. The Business API probe checks readiness on port 18186 inside the pilot container, including its database check. Both PostgreSQL probes check whether the servers accept connections, independently of application authentication. All Docker probes target the Docker Desktop Linux engine through its local named pipe.

Managed model IDs may end in `:free`, including `bansosmontera/deepseek-v4.1-flash:free`. Keep the full ID at or below 160 characters. Install both the updated Admin listener and Business API, then replay the full ordered Admin migrations through the current version before selecting a tagged model. Never run 024 alone against a newer installation. Subsequent migrations replace session and staff functions. Keep the current working model until a synthetic chat succeeds. A 404 can mean that an advertised model or endpoint is unavailable. Do not silently switch to another model or account.

The model indicator checks an exact ID in the loopback router catalog. It does not perform inference. By default the script reads `UMNIA\PilotManagedAI\umnia-ai-policy.json` under local application data. Use `-PolicyFile` when the operator has a different path. Only the configured localhost ports 20127 and 20128 are supported. An invalid or absent policy disables the AI indicators and leaves the router probe on port 20127. The probes use no API key, proxies or redirects.

Run `scripts/test-pilot-readiness.ps1` for offline readiness checks. Run `deploy/windows/tests/test-pilot-health.ps1` from PowerShell to verify the report schema, policy handling and replacement. It uses temporary files and leaves the configured policy untouched.

Set UMNIA_BACKUP_STATUS_DIR on the sign-in service to this directory. The Admin console refreshes every minute, flags samples over three minutes old, and warns when less than 10% of local disk space remains. A stale report is expected between manual publications.
