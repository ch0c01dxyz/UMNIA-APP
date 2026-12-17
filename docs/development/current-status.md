# Verified implementation checkpoint

Snapshot: 2026-12-17. Published history through PR #97. It does not certify production readiness or completion of every planned F2 slice.

## Published and accepted

- Repository `ch0c01dxyz/UMNIA-APP`.
- Accepted baseline `cdfc6779551bcfdd99fbf427095c372be078bf4e`.
- PRs #81–87 added the local Admin console, session and recovery controls, managed AI settings and backup history.
- PRs #88–90 connected business account and module controls, VIP levels, pricing, discounts, vouchers and manual payments. Payment methods have a separate menu.
- PRs #91–92 added usage analytics, per-business AI settings, daily Jakarta summaries and subscription receipts.
- F2-UI-05 per-draft price review and recording is present through commit `108bbd23dc4f982d19bf1846a00885ab48e1ce58` and its merged history.
- F2-UI-06 rental custody UI and recovery guards are present through the merged custody history.
- Simulation lessons are grouped by active modules and include menu paths and owner or staff access rules.
- Encrypted online business backup, local Admin retention, and the verified recovery workflow are present.
- PR #78 delivered Tailwind v4, orange light/dark themes, responsive business navigation, Usaha terminology, and the redesigned local Admin panel. Its final commit passed Business API, Smoke, Web, and both owner-flow Playwright jobs before merge. PR #79 refreshed this checkpoint on the current main tree.

## Verification evidence

- The PR #97 merge commit passed [CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/49921810254) and [Admin API](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/49921810014) on main.
- Isolated checkout QA on 17 December 2026 used 15 orders and database-side approval decisions. Fourteen approvals yielded IDR 287,000. One rejected order contributed nothing. With historical fixtures, receipts and daily totals agreed across all four periods. This exercise used no external payment provider or pilot receipts.

### Earlier evidence

- Nuxt production build passed on the PR #78 source.
- Admin Tailwind stylesheet build passed.
- Focused Playwright tests for simulation and rental chat passed.
- Admin API Go tests passed in the Go 1.26 container.
- Hosted PR #78 checks passed on the exact merge source.

## Current task state

- PR #93 added owner checkout and manual payment review. Regular pricing is the default. VIP pricing needs explicit selection. Empty voucher input applies no discount.
- PR #94 added browser-only bank and QRIS training to local Admin. Training does not contact payment providers or post payments.
- PR #95 added monthly AI metering. AI settings show the current Jakarta month's requests and provider-reported tokens per business, service and model. Missing token reports are shown as incomplete. These figures are informational. No new charges or quota enforcement.
- PR #96 added AI model rankings and daily request counts to Admin Analytics. PR #97 added paid module rankings, active owners and upcoming subscription expiries. See the [report guide](local-admin-console.md#business-reports).
- Install the matching management SQL and broker for checkout. Approval grants subscription access. First activation still checks module dependencies and conflicts. Automatic provider settlement remains pending.
- The next implementation should be selected from the remaining F2 contract and review documents after checking actual `origin/main` history. Historical transition packets under `.local/archive` are evidence and context, not pending work when their commits are already ancestors of `main`.
- Keep technical API route names such as `/workspaces` stable. User-facing labels use `Usaha`.

## Verification limits

- Full manual visual review at every page and viewport after PR #78 was not repeated.
- Production deployment was not performed by this checkpoint.
