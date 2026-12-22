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

Only a PLATFORM_OWNER can terminate sessions, suspend
an identity across all businesses, or pause an existing grant per business.
An in-flight request can finish. A pause preserves history and installation state.
Rental and payment writes belong to separate modules. Legacy grants remain unchanged.
Check umnia_management.audit for the actor, action, reason and result using the
business bootstrap account. Treat reasons as sensitive. Never include credentials.

Back up the whole business database including umnia_management. Before restoring,
recreate the original roles including umnia_management and umnia_management_exec
as NOLOGIN. Preserve database ownership and grants. Reapply the installer after
restore or migration replay and provision the dedicated broker separately. Check
controls and audit before allowing traffic. Restoring a previous backup can revert
recent suspensions. Reconcile access changes and invalidate restored sessions
before reopening. Module archives must never import platform controls.

## Staff and subscriptions

Apply all Admin migrations through 029 before enabling staff enrollment. Upgrade
the API and broker with the business management installer in a maintenance window.
Never run older Admin SQL routines against staff accounts. Migrating backwards
can remove the role restriction. Stop sign-in before restoring an older database
and verify effective account roles and revoked sessions before reopening.

A PLATFORM_OWNER can submit a billing-only enrollment request. The physical
enrollment procedure stays mandatory. BILLING_STAFF may read the user list,
look up options, review receipts, set VIP membership and record manual payments.
A recovery operator requires a separate staff identity. Use a dedicated account
per staff member. Block the account when access ends. Do not share keys.

The catalog supports preview metadata only. A release needs working application
code, simulation, backup and authorization before inclusion in the sellable list.
Prices and promotions are immutable apart from availability. Retire an old code
before replacing it. VIP is personal to the business owner, verified at purchase.
One percentage promotion applies per transaction, rounded to whole rupiah.
Voucher quota is global. Dates are inclusive in Asia/Jakarta. Subscription access
requires a paid period that has started and has not reached its end timestamp.
A prepaid renewal keeps access continuous when it starts at the current expiry.
If there is a gap, access resumes at the next start time. An extension begins
at the later of payment time or current expiry. Existing non-subscription grants
cannot be overwritten.
### Trials and itemized bundles

Install the matching Admin console, Business API and web build, then replay
`management.sql` as described above. No trial or bundle is enabled by default.
In **Harga & Promo → Harga & durasi**, set optional trial days on a single
module plan. Zero or a blank field disables trials. The active owner opens
**Fitur → Langganan modul → Coba gratis** and confirms before the clock starts.
A trial can start once per business and module before a subscription. It never
posts a payment, consumes a voucher or schedules a charge. The owner activates
the module in **Fitur**. A paid extension of that module starts after the trial.

Choose **Paket gabungan** and enter a positive rupiah price for each included
module. Use two or three of the supported modules and at most one Finance
edition. All lines share the selected duration and optional VIP tier. A bundle
cannot switch Finance editions. Use the single-edition flow for that change.
The quote excludes existing grants and currently active subscriptions or trials.
Those modules keep their original expiry. If all lines are covered, there is no
order. A general discount or voucher applies per new module, rounded to whole
rupiah. Only the Finance line can spend or generate Finance credit.

The owner reviews the breakdown before making one transfer. Staff verify one
reference and the total in **Pengguna UMNIA**. On approval the server rechecks
the quote, then records one payment and grants only the missing modules in the
same transaction. If eligibility changed, check the pending order and the
actual transfer before asking for another payment. Never collect twice.
Keep `umnia_management.trials` and the original receipt snapshots in the full
host backup. Reapply the management schema after restore and check both access
and per-module totals.

Never retry a timed-out payment without reviewing its reference in receipts.
Audit the actor via request_id on vip_changes or id on receipts and audit.
Restore the full management schema, including payment and VIP history.

Each bank account or QRIS merchant has a separate configuration. Store a secret
variable name only. Do not put credentials in URLs, audit reasons or descriptions.
These profiles support manual reconciliation. No outbound calls, signature
verification or automatic settlement occur without a provider integration.
