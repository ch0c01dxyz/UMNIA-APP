# Pilot visual review, 20 December 2026

Baseline was main `7932956`. Chromium captured both themes at 360 × 800, 768 × 1024 and 1366 × 870. The QA harness checked the selected theme, document width and right-edge overflow of visible elements within main and the site header, excluding table descendants. It captured full-page screenshots with animations disabled. Fixed bars in a full-page capture can overlay content below the initial viewport.

- 156 business renders covered home, public guide, invite acceptance, login, customers, customer profile, catalog, rates, units, stock, members, modules, drafts, rental settings, quote, custody, payments, payment summary, document profile, finance, AI, simulation, subscription, business guide, business selection and creation. QA used an isolated Windows Compose business database. Invite acceptance had no invitation token and subscriptions lacked a management provider. These two routes covered error states.
- 84 Admin renders covered overview, guide, access, backup, AI, host, operators, users, analytics, income, business, commerce, gateway and health. Playwright loaded the real local Admin assets with intercepted synthetic responses. This verifies layout independently of local Admin authentication and live services.
- All 240 baseline renders passed the automated width and theme checks. The visual review identified UTC labels and raw timestamps in rental screens and an untranslated business label in the customer picker.
- The revised production build passed the same checks for 30 renders of drafts, quotes, custody, payments and payment summary. A synthetic draft from midnight on 1 January 2047 to midnight on 1 February WIB posted 17:00 UTC on the preceding dates and rendered the original local start. Two rate-time tests passed including sub-minute precision.

Evidence remains local under `.local/shots`, `.local/adminshots` and `.local/after` in the pilot-visual worktree. This sample does not establish full keyboard, screen reader, contrast, responsive table scrolling or every permission and loading state. Manual acceptance of sensitive workflows remains open.

## Signed-in keyboard follow-up

In Chromium at 360 px, tabbing from the theme control to Asisten AI placed most of its link outside the horizontal menu. Focus now scrolls the nearest edge into view with space for the outline. All 11 links had an intersection ratio of 1 when tabbing through the 360 × 640 menu.

Across 360, 768 and 1366 px, both themes, a synthetic owner and nine pages (customers, catalog, rates, units, rentals, members, modules, finance and rental payments), the repeat probe recorded 1,692 Tab stops with no covered control or horizontal document overflow. For wrapped links it checked individual line boxes. Native date and month inputs use internal focusable parts. The probe accepted focus within those controls. The test sampled the first controls on each page and did not evaluate screen readers or all dialog and permission states.
