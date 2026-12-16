const $ = (id) => document.getElementById(id);
const mobile = matchMedia("(max-width:48rem)");
function menu(open) {
  document.body.classList.toggle("collapsed", !mobile.matches && !open);
  $("sidebar").classList.toggle("open", mobile.matches && open);
  $("menu").setAttribute("aria-expanded", String(open));
}
mobile.onchange = () => menu(!mobile.matches);
mobile.onchange();
$("menu").onclick = () =>
  menu($("menu").getAttribute("aria-expanded") !== "true");
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && mobile.matches) {
    menu(false);
    $("menu").focus();
  }
});
function show() {
  const target =
    document.querySelector(
      '.section[id="' + CSS.escape(location.hash.slice(1)) + '"]',
    ) || $("overview");
  document
    .querySelectorAll(".section")
    .forEach((el) => el.classList.toggle("active", el === target));
  document.querySelectorAll("nav a").forEach((el) => {
    const active = el.dataset.section === target.id;
    el.classList.toggle("active", active);
    if (active) el.setAttribute("aria-current", "page");
    else el.removeAttribute("aria-current");
  });
  if (mobile.matches) menu(false);
  target.tabIndex = -1;
  target.focus({ preventScroll: true });
  window.scrollTo({ top: 0, behavior: "instant" });
}
window.onhashchange = show;
document.querySelector("nav").onclick = (e) => {
  if (e.target.hash === location.hash) show();
};
show();
let csrf, savedPolicy;
async function request(path, body) {
  const headers = {};
  if (body !== undefined) headers["X-CSRF-Token"] = csrf;
  if (body) headers["Content-Type"] = "application/json";
  const res = await fetch("/auth/" + path, {
    method: body === undefined ? "GET" : "POST",
    headers,
    body: body ? JSON.stringify(body) : undefined,
    cache: "no-store",
    redirect: "error",
  });
  if (res.status === 401) leave();
  if (!res.ok) throw Error();
  if (path === "session") csrf = res.headers.get("X-CSRF-Token");
  if (path !== "logout") return res.json();
}
const date = (value) =>
  new Date(value).toLocaleString("id-ID", {
    timeZone: "Asia/Jakarta",
    dateStyle: "medium",
    timeStyle: "short",
  }) + " WIB";
function row(parent, ...values) {
  const tr = $(parent).insertRow();
  const headings = tr.closest("table").tHead.rows[0].cells;
  values.forEach((value, index) => {
    const td = tr.insertCell();
    td.dataset.heading = headings[index].textContent;
    td.append(value);
  });
  return tr;
}
function identifiedName(name, id) {
  const cell = document.createElement("div");
  cell.textContent = name;
  if (id) {
    const details = document.createElement("details");
    const summary = document.createElement("summary");
    summary.textContent = "ID " + id.slice(0, 8);
    details.append(summary, id);
    cell.append(details);
  }
  return cell;
}
async function audit() {
  try {
    const events = await request("console/audit");
    $("audit-body").replaceChildren();
    for (const e of events)
      row(
        "audit-body",
        date(e.recorded_at),
        identifiedName(e.actor, e.actor_principal_id),
        e.target_principal_id || e.operator_login || "—",
        {
          other_sessions_revoked: "Mengakhiri sesi lain",
          admin_account_block: "Memblokir akses Admin",
          admin_account_unblock: "Membuka blokir Admin",
          admin_account_rename: "Mengubah nama Admin",
          loss_approval_paused: "Menjeda izin persetujuan kunci hilang",
          loss_approval_resumed: "Mengaktifkan izin persetujuan kunci hilang",
        }[e.action] ?? e.action.replaceAll("_", " "),
        e.outcome === "success" ? "Berhasil" : "Gagal",
        e.correlation_id,
      );
    if (!events.length)
      row("audit-body", "Belum ada aktivitas.").cells[0].colSpan = 6;
  } catch {
    $("audit-body").replaceChildren();
    row(
      "audit-body",
      "Riwayat gagal dimuat. Coba muat ulang.",
    ).cells[0].colSpan = 6;
  }
}
$("audit-refresh").onclick = audit;
function save(key, value) {
  return request("console/settings", { key, value });
}
function permissionControl(op) {
  const cell = document.createElement("div");
  if (!op.eligible) {
    cell.textContent = "Perlu pemeriksaan administrator sistem";
    return cell;
  }
  const state = document.createElement("strong");
  state.textContent = op.paused ? "Dijeda" : "Diizinkan";
  cell.append(state);
  if (!op.paused && !op.can_pause) {
    const note = document.createElement("p");
    note.textContent = "Satu petugas harus tetap memiliki izin.";
    cell.append(note);
    return cell;
  }
  const button = document.createElement("button");
  button.className = "secondary";
  button.textContent = op.paused ? "Aktifkan izin" : "Jeda izin";
  button.setAttribute("aria-label", button.textContent + " " + op.login);
  button.onclick = async () => {
    if (
      !confirm(
        button.textContent +
          " persetujuan kunci hilang untuk " +
          op.login +
          "? Persetujuan sebelumnya tetap berlaku.",
      )
    )
      return;
    const status = $("operator-status");
    $("operators-body").inert = true;
    status.textContent = "Menyimpan izin…";
    try {
      await save("loss_permission", {
        login: op.login,
        role_id: op.role_id,
        paused: !op.paused,
      });
      directory((await request("console/settings")).operators || []);
      status.textContent = op.paused
        ? "Izin persetujuan diaktifkan kembali."
        : "Izin persetujuan dijeda.";
      await audit();
    } catch {
      status.textContent =
        "Perubahan belum terkonfirmasi. Muat ulang dan periksa akun petugas serta ketersediaan petugas pengganti.";
    } finally {
      $("operators-body").inert = false;
    }
  };
  cell.append(button);
  return cell;
}
function directory(operators) {
  $("operators-body").replaceChildren();
  if (!operators.length)
    row(
      "operators-body",
      "Belum ada akun operator pemulihan.",
    ).cells[0].colSpan = 5;
  for (const op of operators) {
    const actions = document.createElement("div");
    const name = document.createElement("input");
    name.value = op.label || "";
    name.maxLength = 64;
    name.setAttribute("aria-label", "Nama petugas " + op.login);
    for (const remove of [false, true]) {
      if (remove && !op.label) continue;
      const button = document.createElement("button");
      button.className = "secondary";
      button.textContent = remove
        ? "Hapus nama"
        : op.label
          ? "Simpan"
          : "Tambah nama";
      button.onclick = async () => {
        const label = remove ? "" : name.value.trim();
        if (!remove && !label) {
          name.focus();
          return;
        }
        if (
          remove &&
          !confirm("Hapus nama petugas ini? Hak akses operator tetap sama.")
        )
          return;
        $("operators-body").inert = true;
        try {
          await save("operator_label", { login: op.login, label });
          op.label = label;
          directory(operators);
          $("operator-status").textContent = "Daftar petugas diperbarui.";
        } catch {
          $("operator-status").textContent =
            "Perubahan gagal. Muat ulang dan periksa akses Anda.";
        } finally {
          $("operators-body").inert = false;
        }
      };
      actions.append(button);
    }
    row(
      "operators-body",
      op.login,
      op.enabled ? "Diizinkan" : "Nonaktif",
      permissionControl(op),
      name,
      actions,
    );
  }
}
function policy(value, sync) {
  $("ai-sync").textContent =
    {
      unset:
        "Pembaruan otomatis tersedia. Simpan pengaturan pertama untuk membuat berkas layanan.",
      synced:
        "Berkas layanan sesuai dengan pengaturan tersimpan. Sambungan ke model belum diuji.",
      pending:
        "Berkas layanan belum sesuai dengan pengaturan Admin. Pengaturan lama mungkin masih digunakan. Periksa folder layanan lalu simpan kembali.",
    }[sync] ||
    "Pemasangan manual. Unduh pengaturan tersimpan dan pasang di komputer layanan bisnis.";
  savedPolicy = value;
  $("download").disabled = !value;
  $("ai-state").textContent =
    sync === "pending"
      ? "Belum sinkron"
      : !value
        ? "Belum diatur"
        : sync !== "synced"
          ? "Perlu pemasangan"
          : value.enabled
            ? "Diizinkan"
            : "Nonaktif";
  $("ai-summary").textContent = value?.model || "Kebijakan lokal";
}
async function checkSessions(revoke) {
  const end = $("end-sessions");
  const refresh = $("refresh-sessions");
  const status = $("session-count");
  if (
    revoke &&
    !confirm("Akhiri semua sesi lain pada akun Anda? Anda tetap masuk di sini.")
  )
    return;
  end.disabled = refresh.disabled = true;
  status.textContent = revoke
    ? "Mengakhiri sesi lain…"
    : "Memeriksa sesi lain…";
  try {
    const { count } = await request(
      "console/other-sessions",
      revoke ? null : undefined,
    );
    status.textContent = revoke
      ? count + " sesi lain diakhiri."
      : count
        ? count + " sesi lain masih aktif."
        : "Tidak ada sesi lain yang aktif.";
    end.disabled = revoke || !count;
    if (revoke) await audit();
  } catch {
    status.textContent =
      "Status sesi belum dapat dipastikan. Pilih Periksa lagi.";
  } finally {
    refresh.disabled = false;
  }
}
$("refresh-sessions").onclick = () => checkSessions(false);
$("end-sessions").onclick = () => checkSessions(true);

const enrollment = $("enrollment-form");
let editing;
function editRequest(item) {
  editing = item?.id;
  $("enrollment-label").value = item?.label || "";
  $("enrollment-login").value = item?.login || "";
  $("enrollment-submit").textContent = editing
    ? "Simpan perubahan"
    : "Ajukan Admin";
  $("enrollment-reset").hidden = !editing;
  if (editing) $("enrollment-label").focus();
}
$("enrollment-reset").onclick = () => editRequest();
function enrollmentList(items) {
  if (!Array.isArray(items)) return;
  $("enrollment-submit").disabled = false;
  $("enrollment-list").replaceChildren();
  if (!items.length)
    row("enrollment-list", "Belum ada pengajuan.").cells[0].colSpan = 4;
  for (const item of items) {
    const actions = document.createElement("div");
    if (item.mine) {
      for (const title of ["Edit", "Batalkan"]) {
        const button = document.createElement("button");
        button.className = "secondary";
        button.textContent = title;
        button.onclick = () => {
          if (title === "Edit") editRequest(item);
          else if (confirm("Batalkan pengajuan untuk " + item.login + "?"))
            changeRequest({ action: "cancel", id: item.id });
        };
        actions.append(button);
      }
    } else actions.textContent = "Diajukan Admin lain";
    row(
      "enrollment-list",
      item.label + " (" + item.login + ")",
      item.id,
      date(item.expires_at),
      actions,
    );
  }
}
async function changeRequest(value) {
  const panel = $("enrollment-panel");
  const status = $("enrollment-status");
  if (panel.inert) return;
  panel.inert = true;
  status.textContent = "Memproses pengajuan…";
  try {
    await save("enrollment_request", value);
    editRequest();
    $("enrollment-submit").disabled = true;
    $("enrollment-list").replaceChildren();
    enrollmentList((await request("console/settings")).requests);
    status.textContent =
      value.action === "cancel"
        ? "Pengajuan dibatalkan."
        : "Pengajuan tersimpan. Gunakan nomor terbaru pada tabel.";
    await audit();
  } catch {
    status.textContent =
      "Perubahan belum terkonfirmasi. Muat ulang dan periksa apakah nama akun sudah digunakan atau pengajuan sudah berakhir.";
  } finally {
    panel.inert = false;
  }
}
enrollment.onsubmit = (event) => {
  event.preventDefault();
  const label = $("enrollment-label").value.trim();
  if (!label) {
    $("enrollment-label").focus();
    return;
  }
  changeRequest({
    action: editing ? "edit" : "create",
    id: editing,
    label,
    login: $("enrollment-login").value,
  });
};

const accountPanel = $("account-panel");
function renderAdmins(admins) {
  $("admins").replaceChildren();
  for (const admin of admins) {
    const action = document.createElement("span");
    if (admin.mine) action.textContent = "Akun Anda";
    else if (admin.status === "active" && admin.id && admin.version) {
      const manage = document.createElement("button");
      manage.type = "button";
      manage.className = "secondary";
      manage.textContent = "Kelola";
      manage.setAttribute("aria-label", "Kelola " + admin.display_label);
      manage.onclick = () => openAccount(admin, manage);
      action.append(manage);
    } else action.textContent = "—";
    row(
      "admins",
      identifiedName(admin.display_label, admin.id),
      admin.blocked
        ? "Diblokir"
        : {
            active: "Aktif",
            disabled: "Nonaktif",
            pending: "Menunggu pendaftaran",
          }[admin.status],
      String(admin.credentials),
      date(admin.created_at),
      action,
    );
  }
}
function openAccount(admin, opener) {
  $("account-status").textContent = "";
  $("account-heading").textContent = "Kelola " + admin.display_label;
  $("account-reference").textContent = "ID Admin: " + admin.id;
  $("account-label").value = admin.display_label;
  $("account-toggle").textContent = admin.blocked
    ? "Buka blokir"
    : "Blokir akses";
  $("account-explanation").textContent = admin.blocked
    ? "Setelah blokir dibuka, Admin harus masuk kembali dengan kunci yang sudah terdaftar."
    : "Memblokir akses akan mengakhiri semua sesi akun ini dan mencegahnya masuk. Kunci dan kata sandi tetap terdaftar. Jika kunci hilang, hubungi operator pemulihan.";
  $("account-close").onclick = () => {
    accountPanel.hidden = true;
    opener.focus();
  };
  $("account-form").onsubmit = (e) => {
    e.preventDefault();
    const label = $("account-label").value.trim();
    if (!label || label === admin.display_label) {
      $("account-label").focus();
      return;
    }
    changeAccount(admin, "rename", label);
  };
  $("account-toggle").onclick = () => {
    if (
      confirm(
        $("account-toggle").textContent +
          " untuk " +
          admin.display_label +
          " (ID " +
          admin.id +
          ")?" +
          (admin.blocked
            ? ""
            : " Semua sesi dan pengajuan Admin yang masih menunggu dari akun ini akan dibatalkan."),
      )
    )
      changeAccount(admin, admin.blocked ? "unblock" : "block");
  };
  accountPanel.hidden = false;
  $("account-label").focus();
}
async function changeAccount(admin, action, label) {
  if (accountPanel.inert) return;
  accountPanel.inert = true;
  $("admins").inert = true;
  const status = $("account-status");
  status.textContent = "Menyimpan perubahan…";
  try {
    await save("admin_account", {
      id: admin.id,
      version: admin.version,
      previous: admin.display_label,
      action,
      label,
    });
    const data = await request("console/settings");
    renderAdmins(data.admins);
    enrollmentList(data.requests);
    status.textContent = {
      rename: "Nama Admin diperbarui.",
      block: "Akses diblokir dan semua sesi akun tersebut diakhiri.",
      unblock: "Blokir dibuka. Admin dapat masuk kembali.",
    }[action];
    await audit();
  } catch {
    status.textContent =
      "Perubahan belum terkonfirmasi. Muat ulang dan periksa kembali status akun.";
  } finally {
    accountPanel.hidden = true;
    accountPanel.inert = false;
    $("admins").inert = false;
    status.scrollIntoView({ block: "center" });
  }
}
async function settings() {
  const data = await request("console/settings");
  $("host-state").textContent = "Terbuka";
  $("host-banner").textContent =
    "Akses Admin terbuka saat diperiksa pukul " +
    new Date().toLocaleTimeString("id-ID");
  $("host-name").textContent = location.host;
  $("host-detail").textContent =
    "Akun yang menunggu pemulihan terpisah: " + data.pending_recoveries;
  $("restore-case").textContent =
    data.restore_case || "Belum ada pemulihan host";
  $("activations").textContent = data.activations;
  renderAdmins(data.admins);
  enrollmentList(data.requests);
  directory(data.operators || []);
  policy(data.ai_router, data.ai_sync);
  $("ai-enabled").checked = !!savedPolicy?.enabled;
  $("ai-base-url").value = savedPolicy?.base_url || "http://localhost:20127/v1";
  $("ai-model").value = savedPolicy?.model || "bansosmontera/glm-5.3-flash";
  $("ai-form").querySelector("button").disabled = false;
}
async function backupHistory() {
  const refresh = $("backup-refresh");
  refresh.disabled = true;
  const labels = {
    success: "Berhasil",
    verified: "Terverifikasi",
    retention_failed: "Arsip terverifikasi, pembersihan gagal",
    failed: "Gagal",
  };
  try {
    const report = await request("console/backups");
    const events = report.events || [];
    const backup = events.find((e) => e.action === "backup");
    const restore = events.find((e) => e.action === "restore");
    const empty = report.configured === false ? "Belum terhubung" : "Belum tercatat";
    const outsideHistory = events.length === 20 ? "Di luar 20 kegiatan terakhir atau belum dijalankan" : "";
    $("backup-state").textContent = $("last-backup").textContent =
      backup ? labels[backup.result] : empty;
    $("backup-alert").textContent =
      backup?.result === "failed" || backup?.result === "retention_failed"
        ? "Periksa cadangan terakhir. " + labels[backup.result] + "."
        : Date.parse(report.next) <= Date.now() ? "Jadwal pencadangan terlewat. Periksa tugas pencadangan." :
          !backup ? "Belum ada laporan pencadangan." : "";
    $("last-backup-time").textContent = backup ? date(backup.at) : outsideHistory;
    $("last-restore").textContent = restore ? labels[restore.result] : empty;
    $("last-restore-time").textContent = restore ? date(restore.at) : outsideHistory;
    $("next-backup").textContent = report.next ? date(report.next) : "Belum tersedia";
    $("schedule-note").textContent = !report.next ? "" :
      Date.parse(report.next) <= Date.now() ? "Jadwal terlewat. Periksa tugas di komputer lokal." :
      "Sesuai laporan terakhir";
    $("history-body").replaceChildren();
    for (const event of events) {
      row("history-body", date(event.at),
        event.action === "backup" ? "Pencadangan" : "Pemulihan",
        labels[event.result], event.tag ? event.tag.slice(-12) : "—");
    }
    $("history-table").hidden = !events.length;
    $("history-note").textContent = report.configured === false
      ? "Laporan belum terhubung. Hubungi operator komputer lokal."
      : events.length
        ? "Terverifikasi berarti isi arsip dapat dibaca. Cocokkan nomor arsip untuk melihat hasil pemulihannya."
        : "Belum ada kegiatan yang dilaporkan.";
  } catch {
    $("history-table").hidden = true;
    $("history-body").replaceChildren();
    for (const id of ["backup-state", "last-backup", "last-restore", "next-backup"])
      $(id).textContent = "Tidak tersedia";
    for (const id of ["last-backup-time", "last-restore-time", "schedule-note"])
      $(id).textContent = "";
    $("backup-alert").textContent = "Laporan cadangan tidak tersedia.";
    $("history-note").textContent = "Laporan tidak dapat dibaca. Coba muat ulang atau hubungi operator.";
  } finally {
    refresh.disabled = false;
  }
}
$("backup-refresh").onclick = backupHistory;

function retention(days) {
  $("retention").value = days;
  $("backup-summary").textContent = "Masa simpan " + days + " hari";
  $("backup-form").querySelector("button").disabled = false;
}
for (const id of ["ai", "backup"]) {
  $(id + "-form").onsubmit = async (e) => {
    e.preventDefault();
    const form = e.currentTarget;
    if (form.inert) return;
    form.inert = true;
    const status = $(id + "-status");
    status.textContent = "Menyimpan…";
    try {
      if (id === "ai") {
        const value = {
          enabled: $("ai-enabled").checked,
          model: $("ai-model").value.trim(),
          base_url: $("ai-base-url").value,
        };
        const result = await save("ai_router", value);
        policy(value, result.ai_sync);
        status.textContent = "Pengaturan disimpan di Admin lokal.";
      } else {
        retention(
          (
            await request("backup-retention", {
              days: Number($("retention").value),
            })
          ).days,
        );
        status.textContent = "Masa simpan diperbarui.";
      }
    } catch {
      status.textContent =
        "Penyimpanan belum terkonfirmasi. Muat ulang untuk memeriksa hasilnya.";
    } finally {
      form.inert = false;
    }
  };
}
$("download").onclick = () => {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([JSON.stringify(savedPolicy)], { type: "application/json" }),
  );
  link.download = "umnia-ai-policy.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};
$("logout").onclick = async () => {
  try {
    await request("logout", null);
    channel.postMessage("logout");
    leave();
  } catch {
    $("notice").textContent = "Gagal keluar. Muat ulang untuk memeriksa sesi.";
  }
};
let expiryTimer;
function scheduleExpiry(info) {
  clearTimeout(expiryTimer);
  $("access-expiry").textContent = date(info.expires_at);
  expiryTimer = setTimeout(
    leave,
    Math.max(0, Date.parse(info.expires_at) - Date.now()),
  );
}
function leave() {
  document.body.hidden = true;
  savedPolicy = undefined;
  csrf = undefined;
  location.replace("/");
}
const channel = new BroadcastChannel("umnia-admin-session");
channel.onmessage = leave;
window.addEventListener("pagehide", () => {
  document.body.hidden = true;
});
window.addEventListener("pageshow", (e) => {
  if (e.persisted) location.reload();
});
document.addEventListener("visibilitychange", async () => {
  document.body.hidden = true;
  if (document.hidden) return;
  const previous = csrf;
  try {
    const info = await request("session");
    if (!previous || previous !== csrf) {
      location.reload();
      return;
    }
    scheduleExpiry(info);
    document.body.hidden = document.hidden;
  } catch {
    leave();
  }
});
async function health() {
  const refresh = $("health-refresh");
  if (refresh.disabled) return;
  refresh.disabled = true;
  try {
    const h = await request("console/health");
    $("health-body").replaceChildren();
    $("health-time").textContent = date(h.at);
    const issues = [];
    function service(name, ok, detail) {
      row("health-body", name, ok ? "Terhubung" : "Tidak terhubung", detail);
      if (!ok) issues.push(name);
    }
    service("Aplikasi web", h.web, "Halaman UMNIA");
    service("API Usaha", h.api, "Layanan data aplikasi");
    service("Database Usaha", h.business_db, "Data pengguna dan transaksi");
    service("Database Admin", h.admin_db, "Akun dan pengaturan lokal");
    if (h.ai_enabled) {
      service("Router AI", h.router, "Sambungan lokal");
      row("health-body", "Model AI", h.model_available ? "Terdaftar" : "Tidak ditemukan", h.model);
      if (!h.model_available) issues.push("Model AI");
    } else row("health-body", "AI Sandbox", "Dinonaktifkan", "Periksa pengaturan AI");
    const free = h.disk_free / h.disk_total;
    row("health-body", "Penyimpanan lokal", free < 0.1 ? "Hampir penuh" : "Cukup",
      (h.disk_free / 2 ** 30).toLocaleString("id-ID", { maximumFractionDigits: 1 }) +
      " GiB tersisa (" + Math.floor(free * 100) + "%)");
    if (free < 0.1) issues.push("Penyimpanan lokal");
    const note = Date.now() - Date.parse(h.at) > 180000
      ? "Laporan lebih dari tiga menit. Periksa pemantauan di komputer lokal."
      : issues.length ? "Perlu diperiksa — " + issues.join(", ") : "Layanan terpantau normal.";
    $("health-alert").textContent = note;
    $("health-note").textContent = note + " Pemeriksaan model hanya membaca daftar model.";
  } catch {
    $("health-body").replaceChildren();
    $("health-time").textContent = "Laporan tidak tersedia";
    $("health-alert").textContent = $("health-note").textContent =
      "Periksa sambungan pemantauan layanan lokal.";
  } finally {
    refresh.disabled = false;
  }
}
$("health-refresh").onclick = health;

const moduleLabels = {
  "rental.basic": "Persewaan Sederhana",
  "inventory.basic": "Stok Sederhana",
  "finance.basic": "Keuangan Sederhana",
};
function management(key) {
  const apps = key === "business";
  const part = (name) => $(key + "-" + name);
  const form = part("confirm"), notice = part("notice");
  let page = 1, search = "", busy = false;
  function action(item, command, title, explanation) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "button secondary";
    button.textContent = title;
    button.onclick = () => {
      if (busy) return;
      const label = apps ? item.label + " · " + (moduleLabels[item.module] || item.module) : item.label;
      form.querySelector("h3").textContent = title + " — " + label;
      form.querySelector("p").textContent = explanation + " ID " + item.id;
      form.reset();
      form.hidden = false;
      form.elements.reason.focus();
      form.querySelector('[type="button"]').onclick = () => {
        form.hidden = true;
        button.focus();
      };
      form.onsubmit = async (e) => {
        e.preventDefault();
        if (busy) return;
        const reason = form.elements.reason.value.trim();
        if ([...reason].length < 3) {
          form.querySelector("p").textContent = explanation + " Isi alasan minimal tiga karakter.";
          form.elements.reason.focus();
          return;
        }
        busy = true;
        form.hidden = true;
        notice.textContent = "Memproses tindakan…";
        let message;
        try {
          const result = await request("console/manage", {
            action: command, target: item.id, version: item.version, reason,
            ...(apps ? { module: item.module } : {}),
          });
          message = result.ok ? "Tindakan berhasil." : "Tidak diterapkan. Periksa kembali data terbaru.";
        } catch {
          message = "Hasil belum diketahui. Periksa status sebelum mencoba lagi.";
        }
        busy = false;
        await list(page, message);
        notice.scrollIntoView({ block: "center" });
      };
    };
    return button;
  }
  async function list(next, message = "") {
    if (busy) return;
    busy = true;
    form.hidden = true;
    part("body").replaceChildren();
    part("page").textContent = "";
    part("prev").disabled = part("next").disabled = true;
    notice.textContent = "Memuat data UMNIA…";
    try {
      const data = await request("console/manage", {
        action: apps ? "list_apps" : "list_users", page: next, search,
      });
      page = next;
      for (const item of data.items) {
        const label = identifiedName(item.label, item.id);
        if (apps) {
          row(part("body").id, label, moduleLabels[item.module] || item.module,
            item.blocked ? "Dijeda Admin" : item.active ? "Aktif" : "Belum aktif",
            item.blocked
              ? action(item, "resume_module", "Buka jeda", "Modul dapat digunakan kembali jika diaktifkan Pemilik.")
              : action(item, "pause_module", "Jeda modul", "Hanya transaksi baru di modul ini yang dihentikan. Pembayaran diatur terpisah melalui Keuangan. Riwayat tetap tersimpan."));
        } else {
          const buttons = document.createElement("div");
          buttons.append(item.blocked
            ? action(item, "resume_user", "Buka akses", "Pengguna dapat masuk kembali.")
            : action(item, "suspend_user", "Tangguhkan", "Semua sesi berakhir dan pengguna tidak dapat masuk ke Usaha mana pun."));
          if (item.sessions) buttons.append(" ", action(item, "revoke_sessions", "Akhiri sesi", "Pengguna keluar dari semua perangkat dan dapat masuk kembali."));
          row(part("body").id, label, item.blocked ? "Ditangguhkan" : "Diizinkan", item.sessions, buttons);
        }
      }
      notice.textContent = message + (data.items.length ? "" : " Tidak ada data yang cocok.");
      part("page").textContent = "Halaman " + page;
      part("prev").disabled = page <= 1;
      part("next").disabled = !data.more;
    } catch {
      notice.textContent = message + " Data UMNIA tidak tersedia. Periksa hak Admin utama dan sambungan ke aplikasi.";
    } finally {
      busy = false;
    }
  }
  part("search").onsubmit = (e) => {
    e.preventDefault();
    if (busy) return;
    search = e.target.elements.query.value.trim();
    list(1);
  };
  part("prev").onclick = () => list(page - 1);
  part("next").onclick = () => list(page + 1);
  function visit() {
    form.hidden = true;
    if (location.hash === "#" + key) list(page);
  }
  window.addEventListener("hashchange", visit);
  visit();
}

$("notice").className = "loading";
try {
  const info = await request("session");
  $("operator-name").textContent = $("access-name").textContent =
    info.display_label;
  $("operator-role").textContent = $("access-role").textContent = "Admin utama";
  scheduleExpiry(info);
  management("users");
  management("business");
  setInterval(() => {
    if (!document.hidden) {
      health();
      if (!$("backup-refresh").disabled) backupHistory();
    }
  }, 60000);
  await Promise.all([
    health(),
    settings(),
    backupHistory(),
    checkSessions(false),
    audit(),
    request("backup-retention").then((v) => retention(v.days)),
  ]);
  $("notice").textContent = "";
} catch {
  $("notice").textContent =
    "Sebagian data belum tersedia. Muat ulang halaman untuk mencoba lagi.";
} finally {
  $("notice").className = "";
}
