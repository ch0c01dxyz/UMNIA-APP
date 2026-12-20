# Active rental payments at 20,000 customers

Run `go test -tags scale -count=1 -v -run '^TestActivePaymentsScale$' .` in the Business API Compose test service against a disposable, migrated PostgreSQL database.

The fixture uses HTTP for one handover, manager proposal and owner approval. Bootstrap SQL inserts 19,999 more customers with distinct assets, consumed holds, agreed prices, open custody and approved cash payments. Each rental costs IDR 150,000. Payments range from IDR 50,000 to 69,999, giving **IDR 1,800,010,000 outstanding**.

The test checks the last 100 outstanding customers against four 5,000-row export batches, including each balance, ordering, duplicate IDs and contact exclusion. It checks the last receivables page, totals, and HTTP 409 for a receivables export over 10,000 bills. The local target is at most 10 seconds per read, including HTTP and JSON decoding. It excludes setup, spreadsheet generation and external network latency.

## Baseline on migration 043

Windows Compose with PostgreSQL 16 at `36641494cd5e9958e485cfe591be2687e2041a07` returned the correct 100 balances at offset 19,900 in **151.55 s**. The run failed after the first export query was deliberately cancelled. No export or receivables timings were established on this baseline. Cleanup left zero rows in payments, custody, agreed prices and customers.

The runtime role's query plan put a scan of the totals inside the correlated pending-proposal check. A diagnostic `EXPLAIN ANALYZE` using `pending AS MATERIALIZED` scanned pending once and took 24.34 s. It ran alongside the baseline, so these single observations do not establish a speedup. The plan also showed per-row membership and permission checks on rental data.

## Optimized reads on migration 044

The receivables query computes eligible proposals once and tests membership against their non-null contract IDs. The five read policies retain per-row tenant equality. Membership and view permission are evaluated for the current tenant and subject once per statement. The approvals, deposits, ledger and write policies are unchanged.

Two Windows Compose runs on PostgreSQL 16 returned the expected amounts. In the run with explicit 10-second assertions, the last customer page took 0.585 s. The four customer export requests took 0.477, 0.429, 0.619 and 0.896 s. Receivables page 1,000 took 0.589 s. The over-limit receivables export returned 409 in 0.543 s. This is a single-client QA measurement. It does not establish concurrent production capacity.
