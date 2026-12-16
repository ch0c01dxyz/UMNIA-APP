# Local UMNIA management broker

Run one supervised Python 3.10+ worker per queue after the business management SQL is
installed. Use a protected working directory and PATH. The database login
`umnia_broker_pilot` needs only CONNECT and membership in `umnia_management`.
Keep Docker access and business credentials away from the Admin sign-in process.
The sign-in account is trusted to authenticate and authorize the actor before
writing each request. Any other writer to the queue could impersonate that actor.

An OS administrator must pre-create a dedicated, local, absolute queue directory
and its `in` and `out` children on one filesystem. Protect all ancestors from
renaming or replacement. Do not use links, junctions or network shares.

- Only Admin sign-in may submit requests in `in`. Give the broker list, read
  and delete/rename permissions on incoming files, including inherited permissions.
- Only the broker may write to `out`. Grant sign-in read access to responses.
  Deny all unrelated accounts. Linux needs shared group inheritance on both
  directories and broker directory write permission to consume requests.
  The producer and worker publish files with mode 0640 on Linux.
- Verify ACLs before starting. The script checks path types but cannot verify
  deployment-specific account ACLs. Exclude the queue from backups and logs.

On Windows, pin the worker account's Docker context to the local Linux engine.
Provision a dedicated libpq passfile at `/run/secrets/umnia_broker.pgpass` in
the database container, readable only by its psql account (0600). Replace the
example names with the intended business database and container.

```powershell
python -I scripts/umnia_management_broker.py --directory C:\UMNIA\Management --database business --container business-db --user umnia_broker_pilot
```

On Linux, use the native PostgreSQL client with the service account's protected
`.pgpass` (0600). Both clients connect to 127.0.0.1 port 5432 with password
authentication. Clear inherited database environment overrides.

```sh
python3 -I scripts/umnia_management_broker.py --directory /var/lib/umnia/management --database business --user umnia_broker_pilot
```

The worker polls every 100 ms, atomically claims a UUID request, rejects requests
older than four seconds and never retries a failed dispatch. It removes responses
and abandoned staging files after 60 seconds while running. After a timeout, check
the business audit and reload the affected record before deciding on a new action.
A timeout can occur after commit. Stop submissions before restarting the worker.

## Business installation and recovery

Apply all business migrations first. Use the bootstrap account on the intended
business database with `psql -X -v ON_ERROR_STOP=1 -1 -f services/business-api/operations/management.sql`.
Use the matching Business API build to return a generic login denial on suspension.
Provision the broker separately with SCRAM and no extra memberships. Reject
socket access, require SCRAM for that role on loopback for the chosen database,
and reject other sources before broader host rules. Test both positive and
negative connections. Set UMNIA_MANAGEMENT_DIR on the local sign-in service to
the queue root. Verify the sign-in account cannot write replies or read the passfile.
Stop submissions and drain the queue before maintenance. Never replay queued files.

Only a PLATFORM_OWNER can list business identities, terminate sessions, suspend
an identity across all businesses, or pause an existing grant per business.
An in-flight request can finish. A pause preserves history and installation state.
Rental and payment writes belong to separate modules. No new paid grant is issued.
Check umnia_management.audit for the actor, action, reason and result using the
business bootstrap account. Treat reasons as sensitive. Never include credentials.

Back up the whole business database including umnia_management. Before restoring,
recreate the original roles including umnia_management and umnia_management_exec
as NOLOGIN. Preserve database ownership and grants. Reapply the installer after
restore or migration replay and provision the dedicated broker separately. Check
controls and audit before allowing traffic. Restoring a previous backup can revert
recent suspensions. Reconcile access changes and invalidate restored sessions
before reopening. Module archives must never import platform controls.
