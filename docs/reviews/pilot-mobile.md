# Pilot mobile install check

Use the business origin over HTTPS or a browser-trusted loopback address. After opening UMNIA online, use the browser's install or Add to Home Screen action. A new standalone launch opens the existing login page. Roles, enabled features and sessions are still evaluated online.

The worker only handles same-origin, non-API document navigations. A network failure displays a public Indonesian notice with a link to sign in again. Check payment history before resubmitting a transaction that lost connectivity. No business pages, API responses, credentials, offline drafts or payment queue are stored by the worker. Offline notification is available after the first successful worker installation.

Windows Compose QA used the production Nuxt build and isolated Chromium against loopback. The browser reported no manifest or installability errors and decoded both icons at 192 and 512 pixels. The Playwright case in `proxy-session.spec.ts` verified offline navigation, failed offline API GET and POST, empty Cache Storage and return to sign-in after reconnection. Both system themes fit at 360, 768 and 1366 pixels. Physical Android and iOS installation and offline draft sync were outside this check.
