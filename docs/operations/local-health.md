# Windows pilot health report

Run `scripts/Publish-UmniaHealth.ps1` in PowerShell 7.4 or newer under the Windows pilot operator with local Docker Desktop access. Give the operator write permission on a dedicated local report folder. Give the sign-in account only read and traverse access, inherited by newly created reports. Keep the folder separate from the backup vault and AI policy. Schedule this command every minute with overlapping runs disabled.

~~~powershell
pwsh -NoProfile -NonInteractive -File .\scripts\Publish-UmniaHealth.ps1 -StatusDirectory "$env:LOCALAPPDATA\UMNIA\PilotBackupStatus"
~~~

The script atomically replaces `health.json` and timestamps completion in UTC. A false result can indicate a timeout. A missing or stale file requires checking the scheduled task. The disk figures cover the host volume containing the report, in bytes. Docker virtual disk usage can differ.

The web probe checks the UMNIA title on port 18743. The Business API probe checks readiness on port 18186 inside the pilot container, including its database check. Both PostgreSQL probes check whether the servers accept connections, independently of application authentication. All Docker probes target the Docker Desktop Linux engine through its local named pipe.

The model indicator checks an exact ID in the loopback router catalog. It does not perform inference. By default the script reads `UMNIA\PilotManagedAI\umnia-ai-policy.json` under local application data. Use `-PolicyFile` when the operator has a different path. Only the configured localhost ports 20127 and 20128 are supported. An invalid or absent policy disables the AI indicators and leaves the router probe on port 20127. The probes use no API key, proxies or redirects.

Run `deploy/windows/tests/test-pilot-health.ps1` from PowerShell to verify the report schema, policy handling and replacement. It uses temporary files and leaves the configured policy untouched.

Set UMNIA_BACKUP_STATUS_DIR on the sign-in service to this directory. The Admin console refreshes every minute, flags samples over three minutes old, and warns when less than 10% of local disk space remains.
