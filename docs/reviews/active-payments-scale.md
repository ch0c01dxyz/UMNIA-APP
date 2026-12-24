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

## Concurrent reads and repeated approval on migration 046

Run the entire test with `go test -race -tags scale -count=1 -v -run '^TestActivePaymentsScale$' .` in the disposable test service. The normal CI suite omits the scale tag.

On 23 December 2026, Windows Compose ran Go 1.26.11 and PostgreSQL 16.15 with a temporary in-memory data directory. Each of three rounds began with a manager proposing IDR 25,000 on the same partially paid rental. A shared start signal released seven HTTP requests from four accounts per round. The directory and invoice could show the pending proposal with the previous balance or the posted payment with the lower balance. The test rejects a mix of those states within either response.

| Concurrent request | Observed range with race detection |
|---|---:|
| Owner approving the same proposal twice | 45–152 ms |
| Owner reading receivables page 1,000 | 903–1,284 ms |
| Manager opening the invoice | 656–987 ms |
| Manager reading the first 100 outstanding customers | 1,000–1,379 ms |
| Cashier reading the last 100 customers without contacts or bill details | 281–368 ms |
| Another business attempting to read the report (403) | 79–91 ms |

All 21 requests met the 10-second target. Each pair of approvals returned one 201 and one 200 with the same payment ID. The test checked the payment count, contract balance and total receivables after each round. The final 20,003 payments left IDR 25,000 on this contract and IDR 1,799,935,000 outstanding overall. The race detector reported no issues. Cleanup left zero customers, contracts, proposals and payments.

These local HTTP checks cover three short bursts.

## Three minutes of continuous billing traffic on migration 046

Run `go test -tags scale -count=1 -v -timeout 12m -run '^TestSustainedBillingScale$' .` in the disposable Business API test service. Run the full test because the clients share one rental and one clock. The same 20,000-rental fixture starts afresh for each test.

On 24 December 2026, four clients each issued their next request as soon as the previous one finished. The manager proposed one IDR 1,000 payment every three seconds and the owner approved it immediately. Each invoice and report had to include earlier confirmed payments. An approval in progress could appear in the response. Neither balance could increase or fall ahead of the approvals that had started. Each read had a 10-second local target and each payment pair had to finish before the next scheduled installment.

| Local HTTP read | Samples | Median | 95th percentile | Maximum |
|---|---:|---:|---:|---:|
| Cashier, last 100 customers | 654 | 257 ms | 453 ms | 817 ms |
| Manager, invoice | 215 | 805 ms | 1,266 ms | 1,449 ms |
| Owner, receivables page 1,000 | 160 | 1,111 ms | 1,626 ms | 1,810 ms |
| Owner, rotating 5,000-row export batches | 155 | 1,116 ms | 1,626 ms | 1,853 ms |

All 60 proposal and approval pairs completed on time. The slowest pair took 232 ms. The 1,184 reads and 120 writes took 180.90 seconds including in-flight requests, averaging 7.21 requests per second. Setup, final assertions and cleanup are excluded. The final payment count was 20,060. The contract had IDR 110,000 paid and IDR 40,000 remaining. Total receivables fell by IDR 60,000 to IDR 1,799,950,000.

Windows Compose ran Go 1.26.11 and PostgreSQL 16.15 with 12 logical CPUs and 15.53 GiB available to Docker. Across 35 Docker samples during the run, PostgreSQL averaged about four logical CPUs and peaked at 548 MiB. The Go container, including the HTTP clients, averaged 0.12 CPU and peaked at 152 MiB. The database occupied about 77 MiB in a temporary in-memory directory. The measurements cover one synthetic business on this host. Physical storage latency, many simultaneous businesses, browser rendering, spreadsheet encoding and external network costs remain unmeasured.

## Concurrent billing across 100 businesses on migration 046

Run `go test -tags scale -count=1 -v -timeout 12m -run '^TestMultiBusinessBillingScale$' .` in the disposable Business API test service. Use the full test so all 100 clients participate. Each owner has 200 rentals, distinct balances, and the same customer names, SKU and payment keys as the other businesses. The clients share one HTTP server and a pool limited to 12 runtime database connections for this test.

On 24 December 2026, 100 owners each issued seven sequential requests after a common start signal. The 700 requests completed in 2.106 seconds. This excludes account setup, fixture loading, direct database assertions and cleanup. Each column below summarizes 100 observations from that run.

| Request | Median | 95th percentile | Maximum |
|---|---:|---:|---:|
| Opening receivables | 622 ms | 942 ms | 1,042 ms |
| Another owner's report (403) | 229 ms | 578 ms | 1,043 ms |
| Propose a payment | 118 ms | 371 ms | 574 ms |
| Another owner's approval (403) | 127 ms | 271 ms | 457 ms |
| Approve a payment | 159 ms | 400 ms | 668 ms |
| Repeat the approval | 142 ms | 411 ms | 568 ms |
| Export 200 outstanding customers | 189 ms | 456 ms | 652 ms |

All 200 cross-business requests were denied. Each replay returned the same payment ID. Database checks found 201 payments per business, a net increase of 100 across the fixture. Checks covered all 20,000 exported customer balances, tenant IDs, duplicate names within each business, pending flags and contact exclusion.

A second run took 2.225 seconds on Windows Compose with Go 1.26.11 and PostgreSQL 16.15. Twenty cgroup samples per container during that burst showed an average of 7.55 logical CPUs for PostgreSQL and 1.57 for Go. The highest observed memory readings were 1,019 MiB and 596 MiB respectively, including cache and temporary database storage. The Go container also hosted the test clients. The multi-business, repeated approval and three-minute tests passed together under the race detector. This short burst does not establish sustained production capacity.

## Customer directory in Chromium with 20,000 outstanding rentals

This separate check used the single-business fixture before further installments. A disposable API and the local web image from `16df24a` ran on Windows Compose. Web sources were unchanged through `1cf0714`. Playwright opened the protected customer URL in a fresh Chromium 158 context at each viewport. The first measurement starts at login submission and ends after the 50th row becomes visible and two animation frames elapse. Subsequent measurements include the click, API response, DOM update and two frames.

| Viewport | Theme | Login to list | Next page | Search by exact test email | Reset |
|---|---|---:|---:|---:|---:|
| 1366 × 768 | Default | 1,283 ms | 940 ms | 947 ms | 898 ms |
| 768 × 1024 | Default | 1,177 ms | 920 ms | 951 ms | 882 ms |
| 360 × 800 | Default | 1,208 ms | 960 ms | 938 ms | 881 ms |
| 1366 × 768 | Dark | 1,043 ms | 932 ms | 920 ms | 881 ms |
| 768 × 1024 | Dark | 1,074 ms | 935 ms | 968 ms | 882 ms |
| 360 × 800 | Dark | 1,061 ms | 901 ms | 936 ms | 882 ms |

The first two pages had 100 distinct customer names, search returned one matching row and reset restored the original page. No document overflow, uncaught page errors or failed API responses were observed. Excel download and local save took 4.446 seconds at 1366 pixels in the default theme and 3.430 seconds at 360 pixels in dark mode. Both workbooks passed ZIP integrity checks. Parsing the sheets confirmed the five expected columns, 20,000 unique customers, every balance, no contacts and IDR 1,800,010,000 outstanding. These are individual headless browser observations on one computer. Phone hardware, other browsers and screen reader behavior remain untested here.
