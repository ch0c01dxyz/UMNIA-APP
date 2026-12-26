# Verified implementation checkpoint

Snapshot: 2026-12-26. Published history through PR #142. It does not certify production readiness or completion of every planned F2 slice.

## Published and accepted

- Repository `ch0c01dxyz/UMNIA-APP`.
- [PR #142](https://github.com/ch0c01dxyz/UMNIA-APP/pull/142) at [e97a1a0](https://github.com/ch0c01dxyz/UMNIA-APP/commit/e97a1a02dc425b1042ea8ce8e4549beb5969f829) verified [loss recovery across three roles](../reviews/pilot-tools.md#a1-rental-loss-and-recovery) with an outstanding balance and a deposit credit. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51948805659) passed.
- [PR #141](https://github.com/ch0c01dxyz/UMNIA-APP/pull/141) at [27cd2e3](https://github.com/ch0c01dxyz/UMNIA-APP/commit/27cd2e39c0e9ae3e61e66d75968e60ba0af3f7d0) fixed [keyboard focus and rapid dialog reopening](../reviews/pilot-visual-wib.md) for customer and item records and clarified rate actions. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51646857307) passed. The local web pilot passed login page checks at 360, 768 and 1440 pixels.
- [PR #140](https://github.com/ch0c01dxyz/UMNIA-APP/pull/140) at [e9c3c7b](https://github.com/ch0c01dxyz/UMNIA-APP/commit/e9c3c7b9326b65ea465c15b9c26199d8f3a95379) verified [billing isolation across 100 businesses and two customer spreadsheets](../reviews/active-payments-scale.md). [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51567774740) passed.
- [PR #139](https://github.com/ch0c01dxyz/UMNIA-APP/pull/139) at [1cf0714](https://github.com/ch0c01dxyz/UMNIA-APP/commit/1cf0714df8f218117891ebecf6bc6b1ca745a006) added [sustained billing checks](../reviews/active-payments-scale.md) with four readers and 60 installments in one business. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51424784176) passed.
- [PR #138](https://github.com/ch0c01dxyz/UMNIA-APP/pull/138) at [f1fd6b5](https://github.com/ch0c01dxyz/UMNIA-APP/commit/f1fd6b58df1338a4010a77e91af5a7873674dfd7) verified [concurrent rental approvals and role-specific reads](../reviews/active-payments-scale.md) using 20,000 synthetic rentals. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51363950267) passed. The scale suite runs separately in disposable QA.
- [PR #137](https://github.com/ch0c01dxyz/UMNIA-APP/pull/137) at [463329f](https://github.com/ch0c01dxyz/UMNIA-APP/commit/463329f1bd71ef9bf050e63d2e730ef5f47ae74f) added a [read-only access check after database recovery](../operations/business-online-recovery.md). [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51222141706) passed.
- [PR #136](https://github.com/ch0c01dxyz/UMNIA-APP/pull/136) at [16df24a](https://github.com/ch0c01dxyz/UMNIA-APP/commit/16df24a6243bd91f8dfc93283097c27fe0c32176) added owner-managed API keys for active module status. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51157286883) and [Admin CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51157287770) passed. Signed webhook delivery remains pending.
- [PR #135](https://github.com/ch0c01dxyz/UMNIA-APP/pull/135) at [15ea35f](https://github.com/ch0c01dxyz/UMNIA-APP/commit/15ea35fb67a62293fbffe6e53d3ea0f2719fea24) added one-time module trials and itemized bundle checkout. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51062642487) passed.
- [PR #134](https://github.com/ch0c01dxyz/UMNIA-APP/pull/134) at [e52c290](https://github.com/ch0c01dxyz/UMNIA-APP/commit/e52c2906552c0ffc849e0c6c845ca1e93808b382) restricted paid access to current subscription periods. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51027887987) passed.
- [PR #133](https://github.com/ch0c01dxyz/UMNIA-APP/pull/133) at [218c917](https://github.com/ch0c01dxyz/UMNIA-APP/commit/218c9174992673af97d8e6a3f5723a136d78b792) added pilot evidence storage and free capacity checks. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/51012138775) passed.
- [PR #132](https://github.com/ch0c01dxyz/UMNIA-APP/pull/132) at [494e63f](https://github.com/ch0c01dxyz/UMNIA-APP/commit/494e63fcc2bb0e76d076f781139b20dfc7bd256a) reserved separate space for payment correction evidence in Finance and whole-business backups. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50945409353) passed. The isolated recovery test restored 42 synthetic images.
- [PR #131](https://github.com/ch0c01dxyz/UMNIA-APP/pull/131) at [4b52b40](https://github.com/ch0c01dxyz/UMNIA-APP/commit/4b52b406e5da5511613e8a9fc2b2500e334a20cd) enabled prorated Finance edition changes and subscription credit. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50818112533) and [Admin CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50818112037) passed.
- [PR #130](https://github.com/ch0c01dxyz/UMNIA-APP/pull/130) at [436ed34](https://github.com/ch0c01dxyz/UMNIA-APP/commit/436ed34236b8eb6df921ac6957187290b8adf01f) protected paid rentals and validated component returns during checkpoint recovery. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50779155850) and [Admin CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50779155907) passed.
- [PR #129](https://github.com/ch0c01dxyz/UMNIA-APP/pull/129) at [818fa07](https://github.com/ch0c01dxyz/UMNIA-APP/commit/818fa07b0d39d393f5f2291f17dee5a14a80731b) paginated Excel previews and retained the original row numbers for import errors. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50741368529) passed.
- [PR #128](https://github.com/ch0c01dxyz/UMNIA-APP/pull/128) at [23a753b](https://github.com/ch0c01dxyz/UMNIA-APP/commit/23a753bb524894fa7e92b9115be6da5c571c4066) organized project documentation and excluded local build artifacts. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50700293792) passed.
- [PR #127](https://github.com/ch0c01dxyz/UMNIA-APP/pull/127) at [93ff943](https://github.com/ch0c01dxyz/UMNIA-APP/commit/93ff94347bd7935d7f7b23407fa2bff7ee9c18d3) added [unit and rate import](../reviews/pilot-tools.md#unit-and-rate-import). Both [push CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50684023022) and [PR checks](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50684028785) passed, including Playwright. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50691734169) passed.
- [PR #126](https://github.com/ch0c01dxyz/UMNIA-APP/pull/126) at [47b1890](https://github.com/ch0c01dxyz/UMNIA-APP/commit/47b1890883e551d1e806ef426519ab746d31bbda) scoped rental receivables in chat and added support for tagged local router models. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50666278757) and [Admin API](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50666278746) passed.
- [PR #125](https://github.com/ch0c01dxyz/UMNIA-APP/pull/125) at [30bdbae](https://github.com/ch0c01dxyz/UMNIA-APP/commit/30bdbaef60609b161d0e5f0cf91defe75429e7c9) added [catalog import](../reviews/pilot-tools.md#catalog-import) with column mapping and duplicate checks. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50664635823) passed.
- [PR #124](https://github.com/ch0c01dxyz/UMNIA-APP/pull/124) at [c8ff60e](https://github.com/ch0c01dxyz/UMNIA-APP/commit/c8ff60e4631827fff84ee6579c695077146652db) shipped migration 044 for [active billing reads](../reviews/active-payments-scale.md) and mobile keyboard navigation. [Push CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50646390156) and [PR checks](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50646393615) passed before merge. [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50654310730) runs separately.
- [PR #123](https://github.com/ch0c01dxyz/UMNIA-APP/pull/123) at [fc9d46b](https://github.com/ch0c01dxyz/UMNIA-APP/commit/fc9d46b1b80eebf23f16ce19285e981f8951207f) shipped migration 043 for private [payment correction images](../reviews/pilot-tools.md). [Main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50645052239) passed.
- Previous baseline [5612fb2](https://github.com/ch0c01dxyz/UMNIA-APP/commit/5612fb2d962eba54de2f908a2b77f3047717c380) passed [main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50626372716). [PR #122](https://github.com/ch0c01dxyz/UMNIA-APP/pull/122) added Jakarta-time availability checks for reserved and checked-out units.
- [PR #121](https://github.com/ch0c01dxyz/UMNIA-APP/pull/121) added owner checkpoints, edition previews and receivables in chat at [5b3f0f1](https://github.com/ch0c01dxyz/UMNIA-APP/commit/5b3f0f1cabef1ca7ab7a61b550dd92e7520d30b1) with [main CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50618538041).
- Previous baseline [7ea85b5](https://github.com/ch0c01dxyz/UMNIA-APP/commit/7ea85b5deae2cae19bc03b98ad18d4a77b24997d). Both [CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50603017381) and [Admin API](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50603017382) passed on main.
- [PR #120](https://github.com/ch0c01dxyz/UMNIA-APP/pull/120) delivered migration 042 for directory performance, customer import and export, owner receivables summaries, nine guided tours and WIB display fixes. See the [visual review](../reviews/pilot-visual-wib.md) for coverage and limitations.
- PRs #106–110 verified rental financial corrections and implemented unit recovery, loss approvals, exchange settlements and cost reporting.
- PRs #111–113 delivered deposit payments and reconciliation, and rental receivables due at the agreed rental end.
- PRs #114–117 added invoices, receipts, business identity, reviewed reminders and internal follow-up schedules.
- PRs #118–119 unified customer profiles, manager-only contacts and directory filters. Core and full backups include contact details. Protect downloaded JSON as readable customer data.
- See the [pilot visual review](../reviews/pilot-visual-wib.md) and [recovery evidence](../operations/business-online-recovery.md) for the current test scope.
- PRs #81–87 added the local Admin console, session and recovery controls, managed AI settings and backup history.
- PRs #88–90 connected business account and module controls, VIP levels, pricing, discounts, vouchers and manual payments. Payment methods have a separate menu.
- PRs #91–92 added usage analytics, per-business AI settings, daily Jakarta summaries and subscription receipts.
- F2-UI-05 per-draft price review and recording is present through commit `108bbd23dc4f982d19bf1846a00885ab48e1ce58` and its merged history.
- F2-UI-06 rental custody UI and recovery guards are present through the merged custody history.
- Simulation lessons are grouped by active modules and include menu paths and owner or staff access rules.
- Encrypted online business backup, local Admin retention, and the verified recovery workflow are present.
- PR #78 delivered Tailwind v4, orange light/dark themes, responsive business navigation, Usaha terminology, and the redesigned local Admin panel. Its final commit passed Business API, Smoke, Web, and both owner-flow Playwright jobs before merge. PR #79 refreshed this checkpoint on the current main tree.

## Finance and business dashboard

| PR | Change | Main commit | CI |
| --- | --- | --- | --- |
| [#98](https://github.com/ch0c01dxyz/UMNIA-APP/pull/98) | Admin reporting and reconciliation guide | [`14c1c7a`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/14c1c7ae2267f3d8d7f7b0358ba31759cfe6b11c) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/49974103031) |
| [#99](https://github.com/ch0c01dxyz/UMNIA-APP/pull/99) | Regression coverage for rental overpayments, deposits, change and reversals | [`916d912`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/916d912b3453ac8751248d153f9d8406a6075fb8) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/49981530601) |
| [#100](https://github.com/ch0c01dxyz/UMNIA-APP/pull/100) | Monthly rental results, expenses, deficit confirmation and corrections (032) | [`b18b4a6`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/b18b4a6c039a2b9d47151d2b9f5bf237b797fdbc) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50010754850) |
| [#101](https://github.com/ch0c01dxyz/UMNIA-APP/pull/101) | Cash flow, balances by counterparty and Excel reports (033) | [`944fa0c`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/944fa0c5de8f539b08594e862e6c778da36e439b) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50043605900) |
| [#102](https://github.com/ch0c01dxyz/UMNIA-APP/pull/102) | Loan due dates, Jakarta reminders and six-month cash trends (034) | [`8cb37f4`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/8cb37f479ef091a2ecccc842204241ad36230eed) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50116222700) |
| [#103](https://github.com/ch0c01dxyz/UMNIA-APP/pull/103) | Expense categories, monthly budgets and AI-assisted reviews (035) | [`2399058`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/23990585911b72d5ef58fb93eda69f1700263af9) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50149440143) |
| [#104](https://github.com/ch0c01dxyz/UMNIA-APP/pull/104) | Annual comparisons and simulations based on monthly averages | [`001a616`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/001a6166afa613fd6383e8930116d19751e90194) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50214871482) |
| [#105](https://github.com/ch0c01dxyz/UMNIA-APP/pull/105) | Business health indicators and actionable module notifications | [`8f2feb3`](https://github.com/ch0c01dxyz/UMNIA-APP/commit/8f2feb3d1d5b653ea7a000ced29fcdc9ce554da9) | [Passed](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/50234906450) |

Business API migrations 032 through 035 are in [migrations](../../services/business-api/migrations/). PRs #104 and #105 added no migration.

On **Beranda usaha**, **Kesehatan usaha** shows rentals out on hire and tracked stock for active, entitled modules. Only the owner sees the finance figures. Payment and reversal approvals require both Rental and Finance. **Pusat notifikasi** counts groups of alerts. Opening the page or selecting **Perbarui ringkasan** refreshes the data. No external notifications are sent.

## Verification evidence

- The [23 December pilot recovery drill](../operations/business-online-recovery.md#pilot-recovery-after-pr-136-23-december-2026) matched all 67 tables and views. API sign-in and permissions were tested using synthetic accounts on the isolated copy.

- The PR #105 main run passed 286 Playwright tests. Focused Compose checks passed 36 tests. Isolated browser QA verified a cash deficit of IDR 25,000 and a budget overrun of IDR 5,000 on a budget of IDR 20,000. Revoking Finance access removed the figures after refresh. Dashboard layouts were checked at 360, 768 and 1366 pixels.
- Local pilot checks covered API readiness, rejection of unauthenticated overview requests and the updated API guide. The authenticated dashboard exercise used isolated QA data.

- The PR #97 merge commit passed [CI](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/49921810254) and [Admin API](https://github.com/ch0c01dxyz/UMNIA-APP/actions/runs/49921810014) on main.
- Isolated checkout QA on 17 December 2026 used 15 orders and database-side approval decisions. Fourteen approvals yielded IDR 287,000. One rejected order contributed nothing. With historical fixtures, receipts and daily totals agreed across all four periods. This exercise used no external payment provider or pilot receipts.

### Earlier evidence

- Nuxt production build passed on the PR #78 source.
- Admin Tailwind stylesheet build passed.
- Focused Playwright tests for simulation and rental chat passed.
- Admin API Go tests passed in the Go 1.26 container.
- Hosted PR #78 checks passed on the exact merge source.

## Subscription and AI status

- PR #93 added owner checkout and manual payment review. Regular pricing is the default. VIP pricing needs explicit selection. Empty voucher input applies no discount.
- PR #94 added browser-only bank and QRIS training to local Admin. Training does not contact payment providers or post payments.
- PR #95 added monthly AI metering. AI settings show the current Jakarta month's requests and provider-reported tokens per business, service and model. Missing token reports are shown as incomplete. These figures are informational. No new charges or quota enforcement.
- PR #96 added AI model rankings and daily request counts to Admin Analytics. PR #97 added paid module rankings, active owners and upcoming subscription expiries. See the [report guide](local-admin-console.md#business-reports).
- Install the matching management SQL and broker for checkout. Approval grants subscription access. First activation still checks module dependencies and conflicts. Automatic provider settlement remains pending.

## Pilot QA on the working tree

- Windows Compose tests used a disposable PostgreSQL 16 database with 20,000 synthetic customers, contacts and rental drafts, plus one handed-over rental. Reproduce with `go test -tags scale -count=1 -v -run '^TestCustomerDirectoryScale$' .` in the configured Business API test service. Use a disposable cluster only.
- Before 042, a deep page took 12.37 s and an email search took 14.84 s. The first run after 042 took 0.20 s and 0.55 s respectively. One subsequent run returned all 20,001 customers in five export requests in 0.53 s with no duplicate IDs or contact fields. These are single local HTTP measurements, excluding spreadsheet encoding and network latency. They do not measure 20,000 posted payments.
- Customer Excel imports accept a single mapped sheet with up to 200 rows. An existing or repeated name stops the batch. Separate people with the same name can still be entered manually. Contacts are optional. Imports never post deposits or payments. Test data covered denied actors, preview, invalid contacts, a repeated import and stale preview.
- Owner chat can summarize current rental receivables when Rental and Finance are active. Tests used a simulated provider, including role and entitlement checks.

## Remaining work

- Compare F2 proposals with current code before assigning work. The [payment summary](../../apps/web/pages/workspaces/%5Bid%5D/payment-summary.vue) and [module activation page](../../apps/web/pages/workspaces/%5Bid%5D/modules.vue) already exist. Historical transition packets under `.local/archive` are evidence and context, not pending work when their commits are already ancestors of `main`.
- Keep technical API route names such as `/workspaces` stable. User-facing labels use `Usaha`.

## Verification limits

- Full manual visual review at every page and viewport after PR #78 was not repeated.
- Production deployment was not performed by this checkpoint.
