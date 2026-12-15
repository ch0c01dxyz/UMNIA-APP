import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
const { chromium } = await import(process.env.PLAYWRIGHT_PATH || "playwright");
const base = "https://rootumnia.localhost:8443";
const assets = new URL(
  "../../../services/admin-api/cmd/admin-recovery-server/",
  import.meta.url,
);
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ colorScheme: "light" });
  let revocations = 0;
  let requests = [];
  const errors = [],
    changes = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route(base + "/**", async (route) => {
    const req = route.request(),
      path = new URL(req.url()).pathname;
    if (path.startsWith("/auth/")) {
      if (req.method() === "POST") {
        assert.equal(req.headers()["x-csrf-token"], "fixture");
        if (path === "/auth/console/other-sessions") {
          assert.equal(req.postData(), null);
          revocations++;
          return route.fulfill({ json: { count: 2 } });
        }
        const payload = req.postDataJSON();
        if (payload.key === "enrollment_request") {
          const { action, id, label, login } = payload.value;
          if (action !== "create") assert.equal(id, requests[0].id);
          requests =
            action === "cancel"
              ? []
              : [
                  {
                    id: action + "-id",
                    label,
                    login,
                    mine: true,
                    expires_at: "2026-12-20",
                  },
                ];
        }
        changes.push(payload);
        return route.fulfill({ json: req.postDataJSON() });
      }
      const data = {
        "/auth/session": {
          display_label: "Ayu Pratama",
          expires_at: new Date(Date.now() + 900000).toISOString(),
        },
        "/auth/console/other-sessions": { count: revocations ? 0 : 2 },
        "/auth/console/settings": {
          requests,
          admins: [
            {
              display_label: "Ayu Pratama",
              status: "active",
              credentials: 1,
              created_at: "2026-01-01",
            },
          ],
          operators: [{ login: "umnia_recover_qa", enabled: true }],
          activations: 0,
          pending_recoveries: 1,
        },
        "/auth/console/audit": [
          {
            actor: "<img src=x>",
            recorded_at: "2026-01-01",
            action: "admin_signin",
            outcome: "success",
            correlation_id: "a0bb2ab6-501a-4868-b715-f20a8bb7c40a",
          },
        ],
        "/auth/backup-retention": { days: 7 },
      };
      assert.ok(data[path]);
      return route.fulfill({
        headers: { "X-CSRF-Token": "fixture" },
        json: data[path],
      });
    }
    const name = path === "/console" ? "admin-console.html" : path.slice(1);
    if (
      ![
        "admin-console.html",
        "admin-console.css",
        "admin-theme.js",
        "admin-console.js",
      ].includes(name)
    )
      return route.abort();
    return route.fulfill({
      body: await readFile(new URL(name, assets)),
      contentType: name.endsWith(".html")
        ? "text/html"
        : name.endsWith(".css")
          ? "text/css"
          : "text/javascript",
    });
  });
  await page.goto(base + "/console");
  await page.waitForSelector("#notice:empty", {
    state: "attached",
    timeout: 4000,
  });
  for (const width of [320, 390, 768, 1366]) {
    await page.setViewportSize({ width, height: 850 });
    for (const theme of ["light", "dark"]) {
      if ((await page.locator("html").getAttribute("data-theme")) !== theme)
        await page.click("#theme");
      for (const id of [
        "overview",
        "access",
        "backup",
        "ai",
        "host",
        "operators",
        "business",
      ]) {
        if (width <= 768) await page.click("#menu");
        await page.click('nav [data-section="' + id + '"]');
        await page.waitForSelector("#" + id + ".active", { timeout: 2000 });
        assert.equal(
          await page.evaluate(() => document.documentElement.scrollWidth),
          width,
          id + " " + width,
        );
        if (
          process.env.CAPTURE &&
          ["overview", "access", "operators", "ai", "host"].includes(id)
        ) {
          await page.waitForTimeout(230);
          await page.screenshot({
            path: ".local/" + id + width + theme + ".png",
            fullPage: true,
          });
        }
      }
    }
  }
  assert.equal(await page.locator("td img").count(), 0);
  await page.click('nav a[href="#ai"]');
  await page.check("#ai-enabled");
  await page.click("#ai-form button");
  await page.waitForSelector("#download:enabled", { timeout: 2500 });
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.click("#download"),
  ]);
  assert.deepEqual(JSON.parse(await readFile(await download.path(), "utf8")), {
    enabled: true,
    model: "bansosmontera/glm-5.3-flash",
    base_url: "http://localhost:20127/v1",
  });
  await page.click('nav a[href="#backup"]');
  await page.fill("#retention", "30");
  await page.click("#backup-form button");
  await page.waitForSelector("#backup-status:not(:empty)");
  await page.click('nav a[href="#operators"]');
  await page.fill("#operators-body input", "Operator QA");
  await page.click("#operators-body button");
  await page.waitForSelector("#operator-status:not(:empty)");
  assert.deepEqual(
    changes.map((c) => c.key || c.days),
    ["ai_router", 30, "operator_label"],
  );
  await page.fill("#enrollment-label", "Indah");
  await page.fill("#enrollment-login", "indah.qa");
  await page.click("#enrollment-submit");
  await page.getByText("create-id").waitFor({ timeout: 3000 });
  await page.locator("#enrollment-list").getByText("Edit").click();
  await page.fill("#enrollment-label", "Indah QA");
  await page.click("#enrollment-submit");
  await page.getByText("edit-id").waitFor({ timeout: 3000 });
  page.once("dialog", (dialog) => dialog.accept());
  await page.locator("#enrollment-list").getByText("Batalkan").click();
  await page.getByText("Pengajuan dibatalkan.").waitFor({ timeout: 3000 });
  assert.deepEqual(
    changes.slice(3).map((c) => c.value.action),
    ["create", "edit", "cancel"],
  );
  await page.click('nav a[href="#access"]');
  await page.waitForSelector("#end-sessions:enabled", { timeout: 3000 });
  page.once("dialog", (dialog) => dialog.dismiss());
  await page.click("#end-sessions");
  assert.equal(revocations, 0);
  page.once("dialog", (dialog) => dialog.accept());
  await page.click("#end-sessions");
  await page.getByText("2 sesi lain diakhiri.").waitFor({ timeout: 3000 });
  assert.equal(revocations, 1);
  await page.click("#refresh-sessions");
  await page
    .getByText("Tidak ada sesi lain yang aktif.")
    .waitFor({ timeout: 3000 });
  assert.ok(await page.isDisabled("#end-sessions"));
  await page.route(base + "/", (route) =>
    route.fulfill({ contentType: "text/html", body: "Signed out" }),
  );
  await page.evaluate(() =>
    new BroadcastChannel("umnia-admin-session").postMessage("logout"),
  );
  await page.waitForURL(base + "/", { timeout: 3000 });
  assert.deepEqual(errors, []);
  console.log(
    "PASS 56 layouts, retention, router export, directory and escaped audit",
  );
} finally {
  await browser.close();
}
