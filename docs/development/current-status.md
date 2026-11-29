# Verified implementation checkpoint

Snapshot: 2026-11-29. The integration branch includes per-draft payments and reversals (F2-UI-07 R1), the workspace payment summary (F2-UI-08), Finance Basic activation from the browser (F2-UI-09), the Inventory Basic pilot, and the Admin API health and readiness endpoints.

## Current integration

- Repository: `ch0c01dxyz/UMNIA-APP`.
- [PR #15](https://github.com/ch0c01dxyz/UMNIA-APP/pull/15) added the operational Admin API to `f1-03-identity` at [`3422ea9`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/3422ea92eddb889a7e4abb233a740bc60a4fded1). The [post-merge Admin API smoke test](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46251304239) passed both Compose database outage/recovery and native systemd startup/restart. During the outage, liveness remained available and readiness returned HTTP 503. The systemd test used a containerized PostgreSQL instance.
- The [post-merge application CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46251304234) passed Business API integration, the web build, and all 227 Playwright tests.
- Integration branch `f1-03-identity` reached [`07de7d5`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/07de7d5cf820260c837c6f6578c7bedd3fd4224e) with [Inventory Basic PR #13](https://github.com/ch0c01dxyz/UMNIA-APP/pull/13). The published module provides `inventory.stock.read`, counted receipts and issues, per-workspace stock balances, and owner-only full reversals. Posting a movement and its audit event is atomic.
- The [post-merge workflow](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46203942446) passed Business API integration, the web build, and all 227 Playwright tests. PostgreSQL regression tests covered ledger posting, asset classification isolation, and preservation of asset data and grants across migration reruns.

## UI09 acceptance

- [PR #10](https://github.com/ch0c01dxyz/UMNIA-APP/pull/10) merged at `e4b71cd64200cd5bbd33de7105dca2ae5e350aa3`.
- In **Fitur**, an owner can confirm activation of **Keuangan Sederhana**. The API checks module-management permission and entitlement. The page reads back the installation state and uses a status read to recover after a missing response. Keyboard focus follows the result or returns to the retry button if reading fails again. Operator entitlement provisioning stays separate.
- Before merge, the [UI09 push](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46123462360/attempts/2) and [PR run](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46123465171/attempts/2) each passed 252 Go tests including subtests, the Nuxt build, and 226/226 Playwright tests (197 owner-flow, 29 proxy/session). The merge tree matches the tested head.
- [Integration push 46131279358](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46131279358) records the Go, Nuxt, and Playwright gates for the merge commit. The Go integration gate passed 252 tests including subtests, with zero failures or skips, and Nuxt built successfully.
- A Windows Compose walkthrough using the merge tree passed in Chromium on a fresh workspace. It covered registration and invitation, activation of Rental and Finance Basic with synthetic operator grants, customer and rental setup, agreed price, handover, return, and payment approved by a separate manager. The IDR row showed one posted payment and the expected stored amounts: 100000 paid, 200000 outstanding, and 300000 agreed.
- The same fresh-workspace walkthrough passed on Ubuntu 24.04.5 in WSL2 using the exact integration source. PostgreSQL 16 was installed via APT, the repository's Linux database script provisioned the database roles and migrations, and systemd ran PostgreSQL and the Business API. Nuxt and Chromium ran directly on Linux without Docker.

## UI08 acceptance

- [PR #8](https://github.com/ch0c01dxyz/UMNIA-APP/pull/8) merged at [`4d88460f9cabf7dd0e1eac70d3f1559ad54e801e`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/4d88460f9cabf7dd0e1eac70d3f1559ad54e801e) after the documentation checkpoint in [PR #7](https://github.com/ch0c01dxyz/UMNIA-APP/pull/7).
- UI08 adds **Ringkasan pembayaran** from **Draf sewa**. It shows workspace payment totals and counts per currency for authorized readers using the existing summary GET.
- Before merge, the [UI08 push](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/45105242622) and [PR run](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/45105248023) each passed 252 Go tests including subtests, the Nuxt build, and 225/225 Playwright tests (196 owner-flow, 29 proxy/session). The merged tree differs from that tested feature tree only by the two documentation files from PR #7. All 20 UI08 files match the tested head byte for byte.
- GitHub Actions blocked [UI08 integration push #97](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46113288506) at startup because of billing. The UI09 integration suite includes the UI08 regression cases.

## UI07 acceptance

- UI07 integrated on `f1-03-identity` at [`dba278e0b21e8e8cccd08f1942f07a57e34058db`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/dba278e0b21e8e8cccd08f1942f07a57e34058db) (M, merge of PR #6).
- [PR #5](https://github.com/ch0c01dxyz/UMNIA-APP/pull/5) merged two documents at `3e98dda0201bb06b34b620cf21f20d97315db9f6`: the previous checkpoint and the [UI07 payment proposal](../reviews/f2-ui-07-payment-ui-proposal.md). Its [earlier integration push](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/44978742159) passed 167/167 Playwright tests before PR #6 merged UI07 into `f1-03-identity`.
- [PR #6](https://github.com/ch0c01dxyz/UMNIA-APP/pull/6) merged the final R1 head [`5991d6c982ba30ae12285c957bb7d81eb4da3027`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/5991d6c982ba30ae12285c957bb7d81eb4da3027) at M. With Finance active and entitled, an owner or manager can propose a payment or full reversal from a rental draft; approval requires a different authorized actor. R1 checks the posted record against the proposal: a conflict or contradictory history is not proof of approval.
- **Exact-M verification:** [push #89, run 44986090887, attempt 6](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/44986090887/attempts/6) succeeded. All three jobs checked out M: `business-api` passed 252 Go tests including subtests (199 top-level); `web` built Nuxt; `owner-flow-e2e` passed 202/202 Playwright tests (175 owner-flow, 27 proxy/session). This is the integration push, not a synthetic PR merge run.

`main` is still the initial blueprint at `a107924cc7050f101865bce54c7b715669d56a49`, not the implementation branch.

## Earlier checkpoints

- Checkpoint merged via [PR #3](https://github.com/ch0c01dxyz/UMNIA-APP/pull/3): `docs/f2-checkpoint-next-slice` (`f452643e33c1b46059529724ad94e06e66e93d23`) into `f1-03-identity`, merge commit `12c24e0edf85a113f713e62276731b639b16254f`. 2 files (+97/-10).
- Rental custody UI merged via [PR #4](https://github.com/ch0c01dxyz/UMNIA-APP/pull/4): `feat/f2-ui-06-custody` (`6a5de4e41dc50a06a7254c0b118531f97ae08f60`) into `f1-03-identity`, merge commit `bd1d35b0de82314b4e5970d41aaf231ea01e7256`. Exactly 15 paths (6 source, 8 images, 1 manifest; +3792/-8).
- [PR #4 integration push 44867779294](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/44867779294) verified `bd1d35b`: 199 top-level Go tests (252 with subtests), web checks and 167/167 Playwright tests (142 owner, 25 proxy), including UI06 custody and recovery. The [previous checkpoint](https://github.com/ch0c01dxyz/UMNIA-APP/blob/3e98dda0201bb06b34b620cf21f20d97315db9f6/docs/development/current-status.md?plain=1#L9-L14) retains the intermediate CI receipts.
- Earlier integration (2026-11-19): PR #1 (cleanup) and PR #2 (F2-UI-05 draft prices) merged into `f1-03-identity` at `13bfa099cbb2a2cfbd71869d9db287c01e6c8c29`, verified by [push 44540362581](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/44540362581).

## Evidence limits

The [UI07 screenshot manifest](../../design/screenshots/f2-ui-07/manifest.json) distinguishes live states from injected responses. Controlled browser responses and races test UI behavior, not database isolation; backend evidence comes from the Go integration suite. This checkpoint records no deployment, release, pilot or final F2 certification and does not establish production readiness.

## Remaining F2 scope

The Windows and Linux rental walkthroughs used temporary business services and synthetic data. [PR #14](https://github.com/ch0c01dxyz/UMNIA-APP/pull/14) and [PR #11](https://github.com/ch0c01dxyz/UMNIA-APP/pull/11) merged in that order. The resulting [integration commit](https://github.com/ch0c01dxyz/UMNIA-APP/commit/dd2fbb7a9698a9745597d8f39e840817215e948a) includes the migration 015 provisioning checks, Business/Admin database connection checks, and loopback bindings for the RustFS S3 and console listeners. The [post-merge workflow](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46226957569) records the Business API, web, and owner-flow checks for this commit.

- **Admin scope.** The [Admin API](https://github.com/ch0c01dxyz/UMNIA-APP/tree/3422ea92eddb889a7e4abb233a740bc60a4fded1/services/admin-api) exposes operational probes. Independent Admin user authentication and control-plane operations remain outside this implementation. A follow-up [Ubuntu smoke test](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/46267695888) provisioned PostgreSQL 16 through the Linux installer, started and restarted the Admin service with systemd, and verified HTTP liveness, readiness failure during a database outage, and readiness recovery. [PR #16](https://github.com/ch0c01dxyz/UMNIA-APP/pull/16) contains the workflow change. This test covers the Admin service and database pair on a disposable host.

- **Tax pilot.** The [Surabaya cosplay rental fixture](../../examples/fixtures/surabaya-cosplay-rentals.json) uses a fictional PKP supplier and starts on 29 November 2026. Daily rental rates span IDR 50,000–200,000 per costume set. Each physical item in a set has its own identifier and acquisition cost of IDR 200,000–800,000. The two sets contain ten individually costed items. Their combined acquisition cost uses the full IDR 5,000,000 mock inventory budget. The mock transactions add a user-specified 11% PPN to the rental fee. Outstanding balances include that simulated PPN and deduct recorded payments. Customers can collect the costume in person (COD) or use a courier such as JNE or J&T Express. Courier charges are outside the example totals.
- **Rule review.** Check the national VAT treatment against the supplier's status and the transaction date. Check local PBJT applicability against the service actually supplied. The costume's theme alone does not establish that the supplier sold admission to an entertainment event. Review the [national VAT regulation](https://jdih.kemenkeu.go.id/dok/pmk-131-tahun-2024/overview), the [Surabaya regional regulation](https://jdih.surabaya.go.id/peraturan/4432), and its [2026 amendment](https://jdih.surabaya.go.id/peraturan/4837) for the relevant period. The [tax specification](../07-pricing-tax-operations.md#adaptive-tax-engine) calls for review and a transaction-level rule snapshot before implementing a tax calculation.

Keep the [F2 gate](../../FAST_TRACK.md#empat-fase-langsung-implementasi) open while these requirements are outstanding.
