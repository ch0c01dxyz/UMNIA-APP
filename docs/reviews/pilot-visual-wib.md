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

## Record dialogs and keyboard focus, 24 December 2026

On the pilot web image from `16df24a`, saving a customer or rate left focus on the document body. Rate action names repeated across rows and the delete dialogs had no programmatic description. The updated pages focus a persistent status above the list after a successful change. Cancelling returns focus to the trigger. Rate buttons include the item, period, amount and start time in their accessible names. The visible labels remain Edit and Hapus.

Windows Compose ran a production web build with isolated synthetic data. Two focused Playwright cases in `owner-flow.spec.ts` covered keyboard entry, cancellation, editing, deletion and focus after list refresh. Chromium also checked the following with reduced motion enabled.

- Customers, catalog and rates across three roles, two themes and 360 × 720, 768 × 1024 and 1440 × 900 viewports gave 54 list states. Owners and managers had row actions. Cashiers saw the records without Edit or Hapus buttons.
- The 72 edit and delete dialogs passed checks for initial focus, Tab within the dialog, Escape, return to the trigger, horizontal fit and accessible delete descriptions. The probe checked 234 focus positions using hit testing at the control center and an outline or box shadow.
- Nine additional keyboard saves by a manager at 360 × 640, 768 × 1024 and 1440 × 900 left the visible status focused after the refresh. Local evidence includes 135 captures in `.local/a3-141-shots`. Screenshots were visually sampled.

Both initial CI runs stopped when a record dialog was reopened immediately after cancellation. Closing and reopening in one browser task reproduced the missing customer field on `13fd840`. The component now ignores a queued close event when the dialog has reopened. The regression test checks focus after that event on both customers and items.

These results cover Chromium accessibility information and keyboard behavior. Speech output with a screen reader, physical devices, other browsers and the payment evidence viewer remain outside this check.

## Cross-browser record actions, 26 December 2026

On the pilot web image from `27cd2e3`, saving a customer at 360 × 640 in WebKit could leave the focused confirmation 400 pixels above the screen. Repeated checks still found it there after 2.5 seconds. Focusing with automatic scrolling disabled also left the document body active after some rate changes. The shared helper now scrolls the confirmation into view before focusing it.

At 768 × 1024, the rate table needed 692 pixels in a 647-pixel area. Tabbing to Hapus left its right edge about 31 pixels outside the scroll region in all three engines. Directory tables now use the available container width to choose the existing stacked layout.

Windows Compose QA used synthetic accounts and Playwright 1.65.0. Chromium 158, Firefox 159 and WebKit 27.2 each passed the two focused cases in `owner-flow.spec.ts`. The customer and catalog case runs at 360 × 640 and the rate case at 768 × 1024. After edits and deletions the checks require keyboard focus and an unobscured message center. The rate case also checks horizontal fit.

Separate local checks confirmed the full Edit and Hapus buttons were inside the rate table on tablet in all three engines. The table and its scroll region both measured 647 pixels. An owner used the menu to reach units, members, catalog, prices and customers at 360, 768 and 1440 pixels in each engine. All 45 visits passed checks for the active link, a single main landmark and top-level heading, and Tab entering the page after the skip link. The mobile menu checks included Escape and focus return.

The three-engine rerun of the record dialog checks above covered 162 list states, 216 dialogs, 702 focus positions and 27 manager saves. Each engine produced 135 local captures under `.local/a3-143-*-final-shots`. All automated checks passed. Screenshots were sampled.

These are desktop browser engines with simulated viewport sizes. Physical phones, native screen reader speech and in-person usability remain unverified.
