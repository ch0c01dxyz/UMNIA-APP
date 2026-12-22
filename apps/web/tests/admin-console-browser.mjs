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
  const colleague = {
    id: "12345678-aaaa-bbbb-cccc-123456789012",
    version: "1",
    display_label: "Rani",
    status: "active",
    blocked: false,
    credentials: 1,
    created_at: "2026-01-02",
  };
  const operators = ["qa", "backup"].map((name, i) => ({
    login: "umnia_recover_" + name,
    role_id: String(i + 1),
    eligible: true,
    enabled: true,
    paused: false,
  }));
  let history = {
    next: "2030-03-01T19:00:00Z",
    events: ["restore","backup"].map((action, i) => ({
      action, result: i ? "verified" : "success",
      at: "2026-12-15T19:00:05Z", tag: "business-20261215T190005Z-0123456789ab",
    })),
  };
  let revocations = 0;
  let requests = [];
  let role="PLATFORM_OWNER";
  const actions = [];
  let creditOrder = false;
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
        if (path === "/auth/console/manage") {
          if (payload.action === "analytics") {
            assert.ok([1,7,30,90].includes(payload.days));
            const daily=Array.from({length:payload.days},(_,i)=>({
              day:new Date(Date.UTC(2026,11,16-i)).toISOString().slice(0,10),
              events:i||payload.days===7?0:1200,businesses:i||payload.days===7?0:42,
              ai_requests:i||payload.days===7?0:125,receipts:i?0:1,income:i?"0":"19000"
            }));
            return route.fulfill({json: {as_of:"2026-12-16T01:00:00Z",daily,businesses:daily[0].businesses,models:payload.days===7?[]:[
              {service:"managed",model:"bansosmontera/deepseek-v4.1-flash:free",requests:100,businesses:15,reported:97,tokens:"142000"},
              {service:"openai",model:"model-qa",requests:25,businesses:3,reported:0,tokens:"0"}
            ],usage: payload.days === 7 ? [] : [
              {category:"rental.basic",feature:"",events:1200,businesses:42},
              {category:"rental.basic",feature:"rental_contract_created",events:875,businesses:40},
            ]}});
          }
          if (payload.action==="store"){
            const kind=payload.payload.kind;
            if(kind==="orders")return route.fulfill({json:{records:[{
              id:colleague.id,revision:"a".repeat(32),reference:"QA-ORDER",module:"rental.basic",label:"Contoh Usaha",
              code:"QA",amount:15000,destination:"QRIS",updated:"2026-12-15T19:00:05Z",
              ...(creditOrder ? {module:"finance.basic",previous:"finance.advanced",credit:"100000",applied:"20000",
                remaining:"80000",amount:0,quote_until:"2026-12-15T19:15:05Z"} : {})
            }]}});
            if(kind==="subscriptions"){
              assert.equal(payload.payload.as_of,"2026-12-16T01:00:00Z");
              const empty=payload.payload.days==="7";
              const first=payload.payload.page==="1";
              return route.fulfill({json:{
                more:first&&!empty,
                subscriptions:{active:empty?0:12,expiring:empty?0:1,sales:empty?[]:[{module:"rental.basic",purchases:2,income:"19000"}]},
                records:empty?[]:[{customer:first?"owner@example.test":"other@example.test",label:"Contoh Usaha",module:"rental.basic",valid_until:first?"2026-12-20T01:00:00Z":"2027-01-15T01:00:00Z"}]
              }});
            }
            if(kind==="income"){
              assert.equal(payload.payload.as_of,"2026-12-16T01:00:00Z");
              return route.fulfill({json:{more:payload.payload.page==="1",records:[{
              reference:"TX-QA-"+payload.payload.page,amount:19000,module:"rental.basic",label:"Contoh Usaha",code:"BULANAN",
              destination:"QRIS",paid_at:"2026-12-15T18:00:00Z"
            }]}});
            }
            return route.fulfill({json:{records:[{
              id:colleague.id,code:"TEST",label:"Contoh",enabled:true,kind,
              module:"rental.basic",price:10000,unit:"month",duration:1,
              updated:"2026-12-15T19:00:05Z",
            }]}});
          }
          if (payload.action==="quote")
            return route.fulfill({json:{records:[{amount:9000,revision:"test-revision",module:"rental.basic",valid_until:"2027-01-20T00:00:00Z"}]}});
          if (!payload.action.startsWith("list_")) {
            actions.push(payload);
            return route.fulfill({ json: {ok:true} });
          }
          const app = payload.action === "list_apps";
          return route.fulfill({json:{more:payload.page === 1,items:[{
            id:colleague.id, version:"a".repeat(32), sessions:2, pending_orders:1, vip_revision:"initial",
            label:app ? "Sewa Nusantara" : "pengguna@example.test",
            module:app ? "rental.basic" : "", active:true, blocked:false,
          }]}});
        }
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
        if (payload.key === "admin_account") {
          const { id, version, previous, action, label } = payload.value;
          assert.equal(id, colleague.id);
          assert.equal(previous, colleague.display_label);
          assert.equal(version, colleague.version);
          if (action === "rename") colleague.display_label = label;
          else {
            colleague.blocked = action === "block";
            colleague.version = String(Number(version) + 1);
          }
        }
        if (payload.key === "loss_permission") {
          assert.equal(payload.value.login, operators[0].login);
          assert.equal(payload.value.role_id, operators[0].role_id);
          operators[0].paused = payload.value.paused;
        }
        changes.push(payload);
        if (payload.key === "ai_router")
          return route.fulfill({
            json: {
              saved: true,
              ai_sync: payload.value.enabled ? "synced" : "pending",
            },
          });
        return route.fulfill({ json: req.postDataJSON() });
      }
      if (path === "/auth/console/backups" && history === null)
        return route.fulfill({ status: 503 });
      const data = {
        "/auth/session": {
          display_label: "Ayu Pratama",
          platform_role:role,
          expires_at: new Date(Date.now() + 900000).toISOString(),
        },
        "/auth/console/other-sessions": { count: revocations ? 0 : 2 },
        "/auth/console/settings": {
          requests,
          admins: [
            colleague,
            {
              mine: true,
              id: "self",
              version: "1",
              display_label: "Ayu Pratama",
          platform_role:role,
              status: "active",
              credentials: 1,
              created_at: "2026-01-01",
            },
          ],
          operators: operators.map((op) => ({
            ...op,
            can_pause: operators.some((other) => op !== other && !other.paused),
          })),
          activations: 0,
          pending_recoveries: 1,
        },
        "/auth/console/audit": [
          {
            actor: "<img src=x>",
            actor_principal_id: "48f6ae3b-9510-4a91-92e2-748f3ecdd0cf",
            target_principal_id: colleague.id,
            recorded_at: "2026-01-01",
            action: "admin_signin",
            outcome: "success",
            correlation_id: "a0bb2ab6-501a-4868-b715-f20a8bb7c40a",
          },
        ],
        "/auth/console/health": {
          at:new Date().toISOString(), web:true, api:true, business_db:true,
          admin_db:true, router:true, ai_enabled:true, model_available:true,
          model:"bansosmontera/glm-5.3-flash", disk_free:6e9, disk_total:1e11,
        },
        "/auth/console/backups": history,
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
  assert.equal(await page.textContent("#last-backup"), "Terverifikasi");
  assert.equal(await page.textContent("#last-restore"), "Berhasil");
  assert.match(await page.textContent("#next-backup"), /02[.:]00 WIB/);
  assert.equal(await page.locator("#history-body tr").count(), 2);
  for (const width of [320, 390, 768, 1366]) {
    await page.setViewportSize({ width, height: 850 });
    for (const theme of ["light", "dark"]) {
      if ((await page.locator("html").getAttribute("data-theme")) !== theme)
        await page.click("#theme");
      for (const id of [
        "overview",
        "guide", "commerce", "gateway", "analytics", "income",
        "access",
        "backup",
        "ai",
        "host",
        "operators",
        "users", "health", "business",
      ]) {
        if (width <= 768) await page.click("#menu");
        await page.click('nav [data-section="' + id + '"]');
        await page.waitForSelector("#" + id + ".active", { timeout: 2000 });
        if (["gateway","commerce"].includes(id))
          await page.waitForSelector("#"+id+" tbody tr", {timeout:3000});
        if (id==="income")await page.locator("#sub-body tr").first().waitFor();
        if (id==="gateway") {
          await page.click("#payment-demo summary");
          await page.selectOption("#demo-case","duplicate");
          await page.click("#demo-run");
          assert.equal(await page.locator("#demo-rows tr").count(),2);
          assert.match(await page.innerText("#demo-rows"),/berulang diabaikan/);
          assert.match(await page.innerText("#demo-result"),/Satu bukti.*12\.000,00/);
        }
        if (["users","business","health","analytics","income"].includes(id))
          await page.waitForSelector("#"+id+"-body tr", {timeout:3000});
        assert.equal(
          await page.evaluate(() => document.documentElement.scrollWidth),
          width,
          id + " " + width,
        );
        if (width <= 768 && ["operators", "host", "backup", "users", "health", "business", "commerce", "gateway", "analytics", "income"].includes(id)) {
          assert.ok(
            await page
              .locator("#" + id + " .table-wrap")
              .evaluateAll((tables) =>
                tables.every((t) => t.scrollWidth <= t.clientWidth),
              ),
            id + " table " + width,
          );
        }
        if (
          process.env.CAPTURE &&
          ["overview", "guide", "access", "operators", "ai", "host", "backup", "users", "health", "business", "commerce", "gateway", "analytics", "income"].includes(id)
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
  await page.click('nav a[href="#analytics"]');
  await page.waitForSelector("#analytics-body tr");
  assert.match(await page.innerText("#analytics-body"), /Membuat kontrak sewa/);
  assert.match(await page.innerText("#analytics-modules"), /1\.200/);
  assert.match(await page.innerText("#ai-period"),/125 permintaan/);
  assert.match(await page.innerText("#ai-models"),/142\.000/);
  assert.match(await page.innerText("#ai-models"),/97 dari 100/);
  assert.match(await page.innerText("#ai-models"),/Belum tersedia/);
  await page.click("#ai-trend-link");
  assert.equal(await page.evaluate(()=>document.activeElement.id),"daily-title");
  assert.equal(await page.locator("#daily-body tr").first().locator("td").nth(2).innerText(),"125");
  await page.selectOption("#analytics-days", "7");
  await page.locator("#analytics-note").filter({hasText:"Belum ada aktivitas"}).waitFor();
  assert.equal(await page.locator("#analytics-body tr").count(), 0);
  assert.equal(await page.locator("#daily-body tr").count(), 7);
  assert.equal(await page.locator("#ai-models tr").count(),0);
  assert.match(await page.innerText("#ai-period"),/Belum ada permintaan AI/);
  await page.selectOption("#analytics-days", "1");
  await page.locator("#analytics-body tr").waitFor();
  assert.equal(await page.locator("#daily-body tr").count(),1);
  await page.click('nav a[href="#overview"]');
  await page.locator("#today-events").filter({hasText:"1.200"}).waitFor();
  assert.match(await page.innerText("#today-income"),/19\.000,00/);
  await page.click('nav a[href="#income"]');
  await page.locator("#sub-body tr").first().waitFor();
  assert.match(await page.innerText("#sales-body"),/Persewaan Sederhana/);
  assert.match(await page.innerText("#sub-body"),/Segera berakhir/);
  assert.equal(await page.innerText("#sub-active"),"12");
  assert.equal(await page.innerText("#sub-expiring"),"1");
  assert.equal(await page.locator("#trend-body progress").count(),7);
  await page.click("#trend-next");
  assert.equal(await page.innerText("#trend-page"),"Halaman 2");
  await page.click("#sub-next");
  await page.locator("#sub-body").filter({hasText:"other@example.test"}).waitFor();
  assert.doesNotMatch(await page.innerText("#sub-body"),/Segera berakhir/);
  await page.selectOption("#income-days","7");
  await page.locator("#sub-note").filter({hasText:"Belum ada langganan aktif"}).waitFor();
  assert.equal(await page.locator("#sub-body tr").count(),0);
  await page.selectOption("#income-days","1");
  await page.locator("#income-body tr").waitFor();
  assert.match(await page.innerText("#income-body"),/QRIS · TX-QA/);
  assert.match(await page.innerText("#income-income"),/19\.000,00/);
  await page.click("#income-next");
  await page.locator("#income-body").filter({hasText:"TX-QA-2"}).waitFor();
  assert.equal(await page.isDisabled("#income-next"),true);
  await page.click("#income-prev");
  await page.locator("#income-body").filter({hasText:"TX-QA-1"}).waitFor();
  assert.match(await page.textContent("#health-alert"), /Penyimpanan/);
  await page.click('nav a[href="#guide"]');
  await page.fill("#guide-query", "list_apps");
  assert.equal(await page.locator("#guide details:visible").count(), 1);
  assert.match(await page.innerText("#guide details[open]"), /list_apps/);
  await page.selectOption("#guide-role", "staff");
  assert.match(await page.innerText("#guide-count"), /tidak ditemukan/);
  await page.click("#guide-filter button");
  assert.ok(await page.locator("#guide details:visible").count() > 5);
  await page.click('nav a[href="#business"]');
  await page.click("#business-body button");
  await page.click('#business-confirm [type="button"]');
  assert.equal(actions.length,0);
  for (const key of ["business","users"]) {
    await page.click('nav a[href="#'+key+'"]');
    await page.click("#"+key+"-next");
    await page.getByText("Halaman 2", {exact:true}).first().waitFor({state:"attached"});
    await page.fill("#"+key+"-search input","Sewa");
    await page.click("#"+key+"-search button");
    await page.locator("#"+key+"-body button").first().click();
    await page.fill("#"+key+"-confirm input","Uji lokal");
    await page.click('#'+key+'-confirm [type="submit"]');
    await page.waitForFunction(k=>document.getElementById(k+"-notice").textContent.includes("berhasil"),key);
  }
  assert.deepEqual(actions.map(x=>x.action),["pause_module","suspend_user"]);
  assert.equal(actions[0].module,"rental.basic");
  assert.equal(actions[1].target,colleague.id);
  await page.getByRole("button",{name:"Catat pembayaran",exact:true}).click();
  await page.fill("#member-form [name=reference]","TX-100");
  await page.fill("#member-form [name=reason]","Bukti diperiksa");
  await page.click("#member-form button");
  await page.getByText(/Pastikan.*9.000/).waitFor();
  assert.equal(actions.length,2);
  await page.click("#member-form button");
  await page.getByText(/Pembayaran tercatat/).waitFor();
  assert.equal(actions[2].payload.amount,"9000");
  assert.equal(actions[2].payload.revision,"test-revision");
  await page.click('nav a[href="#commerce"]');
  assert.deepEqual(await page.locator("#offer-kind option").allTextContents(),
    ["Level VIP","Harga & durasi","Diskon","Voucher"]);
  await page.selectOption("#offer-kind","plan");
  await page.click("#offer-edit summary");
  await page.fill("#offer-form [name=code]","STOK01");
  await page.fill("#offer-form [name=label]","Stok bulanan");
  await page.fill("#offer-form [name=duration]","1");
  await page.fill("#offer-form [name=price]","10000");
  await page.fill("#offer-form [name=trial_days]","7");
  await page.fill("#offer-form [name=reason]","Harga baru");
  await page.click("#offer-form button");
  await page.getByText("Perubahan tersimpan.", {exact:true}).waitFor();
  assert.equal(actions[3].payload.price,"10000");
  assert.equal(actions[3].payload.trial_days,"7");
  await page.click("#offer-edit summary");
  await page.selectOption("#offer-form [name=module]","bundle.basic");
  await page.fill('#offer-form [name="part-inventory.basic"]',"30000");
  assert.equal(await page.locator("#offer-form").evaluate(f=>f.checkValidity()),false);
  await page.fill('#offer-form [name="part-rental.basic"]',"10000");
  assert.equal(await page.inputValue("#offer-form [name=price]"),"40000");
  assert.equal(await page.isVisible("#offer-form [name=trial_days]"),false);
  await page.fill("#offer-form [name=code]","COMBO01");
  await page.fill("#offer-form [name=label]","Sewa dan stok");
  await page.fill("#offer-form [name=duration]","1");
  await page.fill("#offer-form [name=reason]","Harga gabungan");
  await page.click("#offer-form button");
  await page.getByText("Perubahan tersimpan.", {exact:true}).waitFor();
  assert.deepEqual(JSON.parse(actions[4].payload.items),{"rental.basic":10000,"inventory.basic":30000});
  assert.equal(actions[4].payload.price,"40000");
  assert.equal(actions[4].payload.trial_days,undefined);
  assert.equal(await page.isVisible("#offer-toggle"),false);
  await page.click('nav a[href="#business"]');
  await page.click("#module-catalog summary");
  await page.fill("#catalog-form [name=module]","salon.basic");
  await page.fill("#catalog-form [name=label]","Salon");
  await page.fill("#catalog-form [name=description]","Daftar layanan");
  await page.fill("#catalog-form [name=release]","1.0.0");
  await page.fill("#catalog-form [name=reason]","Contoh QA");
  await page.click("#catalog-form button");
  await page.getByText("Modul terdaftar sebagai pratinjau.").waitFor();
  assert.equal(actions[5].action,"register_module");
  await page.click('nav a[href="#gateway"]');
  assert.deepEqual(await page.locator("#gateway-kind option").allTextContents(),["Transfer bank","QRIS"]);
  await page.locator("#gateway-rows tr").first().waitFor();
  const demoRequests=[];
  const trackDemo=request=>demoRequests.push(request.method());
  page.on("request",trackDemo);
  await page.click("#payment-demo summary");
  for(const method of ["bank","qris"]){
    await page.selectOption("#demo-method",method);
    for(const [scenario,expected] of Object.entries({
      paid:/nominal cocok/,pending:/Tunggu konfirmasi/,short:/kurang .*5\.000,00/,
      wrong:/tidak cocok/,expired:/sudah berakhir/,duplicate:/berulang diabaikan/
    })){
      await page.selectOption("#demo-case",scenario);
      assert.equal(await page.locator("#demo-rows tr").count(),0);
      await page.click("#demo-run");
      assert.match(await page.innerText("#demo-invoice"),new RegExp(method.toUpperCase()+"-001"));
      assert.match(await page.innerText("#demo-rows"),expected);
      assert.match(await page.innerText("#demo-result"),["paid","duplicate"].includes(scenario)?/Satu bukti/:/Belum ada bukti/);
    }
  }
  await page.click("#demo-reset");
  assert.equal(await page.locator("#demo-log").isVisible(),false);
  assert.equal(await page.inputValue("#demo-method"),"bank");
  page.off("request",trackDemo);
  assert.deepEqual(demoRequests,[]);
  await page.click("#gateway-edit summary");
  await page.locator("#gateway-form [name=destination]").waitFor();
  assert.equal(await page.locator("#gateway-form [name=price]").count(),0);
  await page.selectOption("#gateway-kind","qris");
  await page.click("#gateway-edit summary");
  await page.fill("#gateway-form [name=code]","QA01");
  await page.fill("#gateway-form [name=label]","QRIS QA");
  await page.fill("#gateway-form [name=destination]","Merchant QA");
  await page.fill("#gateway-form [name=reason]","Uji metode");
  await page.click("#gateway-form button");
  await page.locator("#gateway-note").filter({hasText:"Perubahan tersimpan."}).waitFor();
  assert.equal(actions[6].payload.kind,"qris");
  await page.click('nav a[href="#commerce"]');
  assert.equal(await page.inputValue("#offer-kind"),"plan");
  assert.equal(await page.locator("#commerce [name=destination]").count(),0);

  await page.click('nav a[href="#backup"]');
  async function refreshHistory(value) {
    history = value;
    await Promise.all([
      page.waitForResponse((r) => r.url() === base + "/auth/console/backups"),
      page.click("#backup-refresh"),
    ]);
    await page.waitForSelector("#backup-refresh:enabled");
  }
  await refreshHistory({
    ...history, next: "2020-01-01T00:00:00Z",
    events: [{ ...history.events[1], result: "retention_failed" }],
  });
  assert.match(await page.textContent("#schedule-note"), /terlewat/);
  assert.match(await page.textContent("#last-backup"), /pembersihan gagal/);
  assert.equal(await page.textContent("#last-restore"), "Belum tercatat");
  await refreshHistory(null);
  assert.equal(await page.textContent("#last-backup"), "Tidak tersedia");
  assert.equal(await page.locator("#history-body tr").count(), 0);
  await refreshHistory({ events: [] });
  assert.match(await page.textContent("#history-note"), /Belum ada/);
  await refreshHistory({ configured: false });
  assert.match(await page.textContent("#history-note"), /belum terhubung/);
  assert.equal(await page.locator("#retention").inputValue(), "7");
  assert.equal(await page.locator("td img").count(), 0);
  assert.ok(
    (await page.locator("#audit-body").textContent()).includes(colleague.id),
  );
  assert.equal(
    await page.locator("#audit-body summary").textContent(),
    "ID 48f6ae3b",
  );
  await page.click('nav a[href="#ai"]');
  assert.match(
    await page.locator("#ai-sync").textContent(),
    /Pemasangan manual/,
  );
  assert.equal(await page.inputValue("#ai-model"), "bansosmontera/glm-5.3-flash");
  await page.fill("#ai-model", "invalid:model");
  assert.equal(await page.locator("#ai-model").evaluate(el => el.checkValidity()), false);
  await page.fill("#ai-model", "bansosmontera/deepseek-v4.1-flash:free");
  await page.check("#ai-enabled");
  await page.click("#ai-form button");
  await page.waitForSelector("#download:enabled", { timeout: 2500 });
  assert.match(
    await page.locator("#ai-sync").textContent(),
    /Berkas layanan sesuai/,
  );
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.click("#download"),
  ]);
  assert.deepEqual(JSON.parse(await readFile(await download.path(), "utf8")), {
    enabled: true,
    model: "bansosmontera/deepseek-v4.1-flash:free",
    base_url: "http://localhost:20127/v1",
  });
  await page.click('nav a[href="#backup"]');
  await page.fill("#retention", "30");
  await page.click("#backup-form button");
  await page.waitForSelector("#backup-status:not(:empty)");
  await page.click('nav a[href="#operators"]');
  await page.fill("#operators-body input", "Operator QA");
  await page
    .locator("#operators-body")
    .getByText("Tambah nama")
    .first()
    .click();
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
  assert.equal(await page.locator("#admins button").count(), 1);
  await page.click("#admins button");
  assert.ok(
    (await page.locator("#account-reference").textContent()).includes(
      colleague.id,
    ),
  );
  if (process.env.CAPTURE) {
    for (const width of [390, 768, 1366]) {
      await page.setViewportSize({ width, height: 850 });
      await page
        .locator("#account-panel")
        .screenshot({ path: ".local/account" + width + ".png" });
      assert.equal(
        await page.evaluate(() => document.documentElement.scrollWidth),
        width,
      );
    }
  }
  await page.fill("#account-label", "Rani QA");
  await page.click("#account-form button");
  await page.getByText("Nama Admin diperbarui.").waitFor({ timeout: 3000 });
  await page.click("#admins button");
  page.once("dialog", (dialog) => dialog.dismiss());
  await page.click("#account-toggle");
  assert.equal(colleague.blocked, false);
  for (const action of ["block", "unblock"]) {
    page.once("dialog", (dialog) => dialog.accept());
    await page.click("#account-toggle");
    await page.waitForSelector("#account-panel", {
      state: "hidden",
      timeout: 3000,
    });
    assert.equal(colleague.blocked, action === "block");
    if (colleague.blocked) {
      await page
        .getByText("Diblokir", { exact: true })
        .waitFor({ timeout: 3000 });
      await page.click("#admins button");
    }
  }
  assert.deepEqual(
    changes.slice(6).map((c) => c.value.action),
    ["rename", "block", "unblock"],
  );
  await page.click('nav a[href="#operators"]');
  const pause = page.getByRole("button", {
    name: "Jeda izin umnia_recover_qa",
  });
  page.once("dialog", (dialog) => dialog.dismiss());
  await pause.click();
  assert.equal(operators[0].paused, false);
  page.once("dialog", (dialog) => dialog.accept());
  await pause.click();
  await page.getByText("Izin persetujuan dijeda.").waitFor({ timeout: 3000 });
  assert.equal(
    await page.getByRole("button", { name: /Jeda izin/ }).count(),
    0,
  );
  await page
    .getByText("Satu petugas harus tetap memiliki izin.")
    .waitFor({ timeout: 3000 });
  page.once("dialog", (dialog) => dialog.accept());
  await page
    .getByRole("button", { name: "Aktifkan izin umnia_recover_qa" })
    .click();
  await page
    .getByText("Izin persetujuan diaktifkan kembali.")
    .waitFor({ timeout: 3000 });
  assert.equal(
    await page.getByRole("button", { name: /Jeda izin/ }).count(),
    2,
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
  await page.click('nav a[href="#ai"]');
  await page.uncheck("#ai-enabled");
  await page.click("#ai-form button");
  await page
    .getByText(/Pengaturan lama mungkin masih digunakan/)
    .waitFor({ timeout: 3000 });
  assert.equal(await page.locator("#ai-state").textContent(), "Belum sinkron");
  role="BILLING_STAFF";
  await page.reload();
  await page.locator("#users-body tr").waitFor({timeout:5000});
  assert.equal(await page.locator("nav a").count(),2);
  assert.equal(await page.getByRole("button",{name:"Tangguhkan"}).count(),0);
  await page.getByRole("button",{name:"Atur VIP"}).click();
  await page.selectOption("#member-form [name=tier]","TEST");
  await page.fill("#member-form [name=ends]","2030-01-31");
  await page.fill("#member-form [name=reason]","Verifikasi VIP");
  await page.click("#member-form button");
  await page.getByRole("button",{name:"Simpan level"}).click();
  await page.getByText("Level tersimpan.", {exact:true}).waitFor();
  assert.equal(actions.at(-1).payload.revision,"initial");
  for(const [decision,confirmation,expected] of [
    ["reject","Konfirmasi penolakan","Pengajuan ditolak"],
    ["approve","Konfirmasi uang diterima","Hak langganan"],
    ["approve","Konfirmasi tanpa transfer","Edisi telah berubah"]
  ]){
    creditOrder = confirmation === "Konfirmasi tanpa transfer";
    const before=actions.length;
    await page.getByRole("button",{name:"Pesanan (1)",exact:true}).click();
    await page.locator("#order-body button").click();
    const summary=await page.innerText("#member-note");
    if(creditOrder){
      assert.match(summary,/Kredit dipakai.*20\.000,00.*Sisa kredit.*80\.000,00/);
      assert.match(summary,/Beralih dari Keuangan Lengkap.*100\.000,00.*Setujui sebelum.*Tidak perlu transfer/);
    } else assert.match(summary,/QA-ORDER.*15\.000,00/);
    await page.selectOption("#member-form [name=decision]",decision);
    await page.fill("#member-form [name=reason]","Pemeriksaan QA");
    await page.getByRole("button",{name:"Periksa keputusan"}).click();
    assert.equal(actions.length,before);
    await page.getByRole("button",{name:confirmation}).click();
    await page.locator("#member-note").filter({hasText:expected}).waitFor();
    assert.equal(actions.at(-1).action,"review_order");
    assert.deepEqual(actions.at(-1).payload,{id:colleague.id,revision:"a".repeat(32),decision});
  }
  await page.route(base + "/", (route) =>
    route.fulfill({ contentType: "text/html", body: "Signed out" }),
  );
  await page.evaluate(() =>
    new BroadcastChannel("umnia-admin-session").postMessage("logout"),
  );
  await page.waitForURL(base + "/", { timeout: 3000 });
  assert.deepEqual(errors, []);
  console.log(
    "PASS 112 layouts, guide, business management, health, retention, router export, directory and escaped audit",
  );
} finally {
  await browser.close();
}
