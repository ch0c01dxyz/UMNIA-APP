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
let billingOnly=false;
function show() {
  if(billingOnly && !["#users","#guide"].includes(location.hash)){
    history.replaceState(null,"","#users");
  }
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
  $("enrollment-role").value=item && !item.billing?"owner":"billing";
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
      item.label + " (" + item.login + ") · " + (item.billing?"Staf pembayaran":"Admin utama"),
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
    billing: $("enrollment-role").value==="billing",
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
      identifiedName(admin.display_label+(admin.billing?" · Staf pembayaran":""), admin.id),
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
  "finance.advanced": "Keuangan Lengkap",
};
function analytics() {
  const categories = { ...moduleLabels, core: "Pengelolaan Usaha", ai: "AI", customer: "Pelanggan", catalog: "Barang dan unit" };
  const features = {
    workspace_created: "Membuat Usaha", invite_created: "Mengundang pegawai", invite_accepted: "Menerima undangan",
    staff_updated: "Mengubah data pegawai", module_activated: "Mengaktifkan modul", module_deactivated: "Menonaktifkan modul",
    workspace_backup_restored: "Memulihkan cadangan", ai_settings_changed: "Mengatur AI",
    ai_chat_requested: "Bertanya ke Asisten AI", ai_sandbox_requested: "Mencoba AI Sandbox",
    customer_created: "Menambah pelanggan", customer_updated: "Mengubah pelanggan", customer_deleted: "Menghapus pelanggan",
    catalog_item_created: "Menambah barang", catalog_item_updated: "Mengubah barang", catalog_item_deleted: "Menghapus barang",
    asset_registered: "Mendaftarkan unit", asset_components_saved: "Mencatat kelengkapan unit",
    financing_recorded: "Mencatat modal, utang atau piutang", financing_reversed: "Mengoreksi modal, utang atau piutang",
    finance_budget_set: "Mengatur anggaran bulanan",
    expense_recorded: "Mencatat pengeluaran", expense_reversed: "Mengoreksi pengeluaran",
    inventory_movement_posted: "Mencatat perubahan stok", customer_deposit_adjusted: "Menyesuaikan deposit",
    rental_payment_proposed: "Mengajukan pembayaran", rental_payment_posted: "Mengonfirmasi pembayaran",
    rental_payment_reversal_proposed: "Mengajukan koreksi pembayaran", rental_payment_reversal_posted: "Mengonfirmasi koreksi pembayaran",
    price_version_created: "Menambah tarif", price_version_replaced: "Mengubah tarif", price_version_removed: "Menghapus tarif",
    agreed_price_recorded: "Menyepakati harga", hold_created: "Memesan unit", hold_released: "Melepas pesanan unit",
    rental_contract_created: "Membuat kontrak sewa", rental_handed_over: "Menyerahkan unit",
    rental_returned: "Menerima pengembalian", rental_returned_damaged: "Mencatat kerusakan", rental_loss_declared: "Mencatat kehilangan",
    rental_component_receipt_recorded: "Memeriksa kelengkapan", rental_late_fee_settings_saved: "Mengatur denda keterlambatan",
  };
  const number = n => n.toLocaleString("id-ID");
  const money = n => BigInt(n).toLocaleString("id-ID",{style:"currency",currency:"IDR",minimumFractionDigits:2});
  const dayName = day => new Date(day+"T00:00:00+07:00").toLocaleDateString("id-ID",{timeZone:"Asia/Jakarta",dateStyle:"medium"});
  function metric(id, value, hint) {
    $(id).textContent = value;
    $(id+"-hint").textContent = hint;
  }
  function pageControls(name,page,more,loadPage) {
    $(name+"-page").textContent = "Halaman "+page;
    for (const [suffix,step,disabled] of [["prev",-1,page===1],["next",1,!more]]) {
      const button = $(name+"-"+suffix);
      button.disabled = disabled;
      button.onclick = () => loadPage(page+step);
    }
  }
  $("ai-trend-link").onclick=()=>{
    $("daily-title").focus({preventScroll:true});
    $("daily-title").scrollIntoView({block:"center"});
  };
  function modelRows(models,daily){
    const services={managed:"AI UMNIA",openai:"BYOK · OpenAI",deepseek:"BYOK · DeepSeek",unknown:"Layanan belum tercatat"};
    const requests=daily.reduce((sum,d)=>sum+d.ai_requests,0);
    $("ai-period").textContent=requests ? number(requests)+" permintaan selama periode ini · "+number(daily[0].ai_requests)+" hari ini" : "Belum ada permintaan AI pada periode ini.";
    $("ai-ranking").hidden=!models.length;
    for(const [i,m] of models.entries()){
      const title=document.createElement("div");
      const name=document.createElement("strong");
      name.textContent=(i+1)+". "+(m.model==="unknown"?"Model belum tercatat":m.model);
      title.append(name,document.createElement("br"),services[m.service]);
      row("ai-models",title,number(m.requests),number(m.businesses),m.reported?number(BigInt(m.tokens)):"Belum tersedia",number(m.reported)+" dari "+number(m.requests));
    }
  }
  function dailyRows(days,page=1) {
    $("daily-body").replaceChildren();
    for (const d of days.slice((page-1)*10,page*10))
      row("daily-body",dayName(d.day),number(d.events),number(d.ai_requests ?? 0),number(d.businesses),number(d.receipts),money(d.income));
    pageControls("daily",page,page*10<days.length,n=>dailyRows(days,n));
  }
  function trendRows(daily,page=1){
    const peak=daily.reduce((best,d)=>BigInt(d.income)>BigInt(best.income)?d:best);
    $("trend-note").textContent=peak.income==="0"?"Belum ada pemasukan pada periode ini.":
      "Tertinggi pada "+dayName(peak.day)+" · "+money(peak.income);
    $("trend-body").replaceChildren();
    for(const d of daily.slice((page-1)*7,page*7)){
      const bar=document.createElement("progress");
      bar.max=100;
      bar.value=peak.income==="0"?0:Number(BigInt(d.income)*100n/BigInt(peak.income));
      bar.setAttribute("aria-label","Pemasukan "+dayName(d.day)+" dibanding hari tertinggi");
      row("trend-body",dayName(d.day),bar,money(d.income));
    }
    pageControls("trend",page,page*7<daily.length,n=>trendRows(daily,n));
  }
  async function subscriptionPage(seq,days,as_of,page=1){
    $("sub-prev").disabled=$("sub-next").disabled=true;
    $("sub-body").replaceChildren();
    $("sub-note").textContent="Memuat langganan…";
    try {
      const data=await request("console/manage",{action:"store",payload:{kind:"subscriptions",days:String(days),as_of,page:String(page)}});
      if(seq!==epoch)return;
      const {active,expiring,sales}=data.subscriptions;
      $("sub-active").textContent=number(active);
      $("sub-expiring").textContent=number(expiring);
      $("sales-body").replaceChildren();
      for(const sale of sales)
        row("sales-body",moduleLabels[sale.module]||sale.module,number(sale.purchases),money(sale.income));
      if(!sales.length)row("sales-body","Belum ada transaksi berbayar","0",money(0));
      $("sub-note").textContent=active?"Diurutkan dari tanggal berakhir terdekat. Perpanjangan sudah diperhitungkan.":"Belum ada langganan aktif.";
      for(const r of data.records||[]){
        const soon=Date.parse(r.valid_until)-Date.parse(as_of)<=7*86400000;
        row("sub-body",r.customer,r.label,moduleLabels[r.module]||r.module,(soon?"Segera berakhir · ":"")+date(r.valid_until));
      }
      pageControls("sub",page,data.more,n=>subscriptionPage(seq,days,as_of,n));
    }catch{
      if(seq===epoch)$("sub-note").textContent="Langganan belum dapat dimuat. Tekan Muat ulang di atas.";
    }
  }
  let epoch=0;
  async function receiptPage(seq,days,report,page=1){
    $("income-prev").disabled=$("income-next").disabled=true;
    $("income-body").replaceChildren();
    try{
        const data=await request("console/manage",{action:"store",payload:{kind:"income",days:String(days),page:String(page),as_of:report.as_of}});
        if(seq!==epoch)return;
        if(data.ok===false)throw Error();
        for(const r of data.records||[])
          row("income-body",date(r.paid_at),r.label,(bundleSummary(r.lines)||moduleLabels[r.module]||r.module)+" · "+r.code+(r.promo?" · Promo "+r.promo:""),r.destination+" · "+r.reference,money(r.amount));
        if(!data.records?.length)$("income-note").textContent+=" · Belum ada pembayaran pada halaman ini.";
        pageControls("income",page,data.more,n=>receiptPage(seq,days,report,n));
    }catch{
      if(seq===epoch)$("income-note").textContent="Riwayat pembayaran belum dapat dimuat. Tekan Muat ulang.";
    }
  }
  async function load() {
    const seq=++epoch;
    const view=document.querySelector(".section.active")?.id;
    if (!["overview","analytics","income"].includes(view)) return;
    const prefix=view==="overview"?"today":view;
    const notice=$(prefix+"-note");
    const days=Number($(prefix+"-days")?.value || 1);
    const income=view==="income";
    const pager=income?"income":"daily";
    if(view!=="overview") {
      $(pager+"-prev").disabled=$(pager+"-next").disabled=true;
      $(pager+"-page").textContent="";
    }
    const scope=view==="analytics"?"period":prefix;
    $("sub-body").replaceChildren();
    if(income){
      for(const id of ["trend-body","sales-body"])$(id).replaceChildren();
      for(const id of ["trend-note","sub-note","trend-page","sub-page"])$(id).textContent="";
      for(const id of ["trend-prev","trend-next","sub-prev","sub-next"])$(id).disabled=true;
      $("sub-active").textContent=$("sub-expiring").textContent="—";
    }
    const rows=income?["income-body"]:view==="analytics"?["daily-body","analytics-body","analytics-modules","ai-models"]:[];
    if(view==="analytics"){
      $("ai-ranking").hidden=true;
      $("ai-period").textContent="";
    }
    for(const id of rows)$(id).replaceChildren();
    for(const field of income?["income","count","today"]:["events","businesses","income"])
      metric(scope+"-"+field,"—","");
    notice.textContent="Memuat ringkasan…";
    try {
      const report=await request("console/manage",{action:"analytics",days});
      if(seq!==epoch)return;
      const {usage=[],daily,businesses}=report;
      const today=daily[0];
      const total=daily.reduce((sum,d)=>sum+BigInt(d.income),0n);
      const count=daily.reduce((sum,d)=>sum+d.receipts,0);
      const events=daily.reduce((sum,d)=>sum+d.events,0);
      const period=days===1?dayName(today.day):dayName(daily.at(-1).day)+" – "+dayName(today.day);
      const top=usage.find(r=>r.feature);
      const group=usage.find(r=>!r.feature);
      notice.textContent=period+" · Diperbarui "+date(report.as_of);
      if (income) {
        metric("income-income",money(total),"Seluruh halaman");
        metric("income-count",number(count),"Termasuk paket gratis");
        metric("income-today",money(today.income),number(today.receipts)+" bukti hari ini");
        trendRows(daily);
        await receiptPage(seq,days,report);
        if(seq!==epoch)return;
        await subscriptionPage(seq,days,report.as_of);
      } else {
        metric(scope+"-events",number(events),top?"Terpopuler · "+features[top.feature]+" ("+number(top.events)+")":"Belum ada aktivitas");
        metric(scope+"-businesses",number(businesses),group?"Paling sering dipakai · "+categories[group.category]:"Belum ada penggunaan");
        metric(scope+"-income",money(total),number(count)+" bukti pembayaran");
        if(view==="overview")return;
        if(!usage.length)notice.textContent+=" · Belum ada aktivitas tercatat pada periode ini.";
        for (const {category,feature,events,businesses} of usage) {
          const counts=[number(events),number(businesses)];
          if(feature)row("analytics-body",features[feature],categories[category],...counts);
          else row("analytics-modules",categories[category],...counts);
        }
        modelRows(report.models||[],daily);
        dailyRows(daily);
      }
    } catch {
      if(seq===epoch)notice.textContent="Data belum dapat dimuat. Periksa penghubung UMNIA lalu muat ulang.";
    }
  }
  for(const name of ["analytics","income"]) {
    $(name+"-days").onchange=()=>load();
    $(name+"-refresh").onclick=()=>load();
  }
  $("today-refresh").onclick=()=>load();
  window.addEventListener("hashchange",()=>load());
  load();
}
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
            (item.blocked ? "Dijeda Admin" : Date.parse(item.expires)<=Date.now() ? "Kedaluwarsa" : item.active ? "Aktif" : "Belum aktif")+
              (item.expires ? " · Batas sewa "+date(item.expires) : ""),
            item.updated ? date(item.updated) : "—",
            item.blocked
              ? action(item, "resume_module", "Buka jeda", "Modul dapat digunakan kembali jika diaktifkan Pemilik.")
              : action(item, "pause_module", "Jeda modul", "Hanya transaksi baru di modul ini yang dihentikan. Pembayaran diatur terpisah melalui Keuangan. Riwayat tetap tersimpan."));
        } else {
          const buttons = document.createElement("div");
          if(!billingOnly)buttons.append(item.blocked
            ? action(item, "resume_user", "Buka akses", "Pengguna dapat masuk kembali.")
            : action(item, "suspend_user", "Tangguhkan", "Semua sesi berakhir dan pengguna tidak dapat masuk ke Usaha mana pun."));
          if (!billingOnly && item.sessions) buttons.append(" ", action(item, "revoke_sessions", "Akhiri sesi", "Pengguna keluar dari semua perangkat dan dapat masuk kembali."));
          buttons.append(" ",control(item.pending_orders?"Pesanan ("+item.pending_orders+")":"Pesanan",()=>memberPanel(item,"Pesanan")));
          for(const title of ["Atur VIP","Catat pembayaran","Riwayat"])
            buttons.append(" ",control(title,()=>memberPanel(item,title)));
          label.append(document.createElement("br"),item.vip ? "VIP "+item.vip+" · "+calendar(item.vip_until) : "Reguler");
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
  billingOnly=info.platform_role==="BILLING_STAFF";
  $("operator-role").textContent = $("access-role").textContent = billingOnly?"Staf pembayaran":"Admin utama";
  if(billingOnly){
    for(const link of document.querySelectorAll("nav a"))
      if(!["users","guide"].includes(link.dataset.section))link.remove();
    show();
  }
  scheduleExpiry(info);
  management("users");
  if(!billingOnly){
    management("business");
    analytics();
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
  }
  $("notice").textContent = "";
} catch {
  $("notice").textContent =
    "Sebagian data belum tersedia. Muat ulang halaman untuk mencoba lagi.";
} finally {
  $("notice").className = "";
}

const guideTopics = [...document.querySelectorAll("#guide [data-guide]")];
function filterGuide() {
  const role = $("guide-role").value;
  const words = $("guide-query").value.toLowerCase().trim().split(/\s+/);
  let count = 0;
  for (const topic of guideTopics) {
    const content = topic.textContent.toLowerCase();
    topic.hidden = (role && !topic.dataset.guide.split(" ").includes(role)) ||
      !words.every((word) => content.includes(word));
    if (!topic.hidden) count++;
    topic.open = !topic.hidden && (words[0] ? count === 1 : topic === guideTopics[0]);
  }
  $("guide-count").textContent = count
    ? count + " topik tersedia. Pilih judul untuk membuka atau menutup."
    : "Topik tidak ditemukan. Coba kata lain atau tampilkan semua.";
}
$("guide-filter").oninput = filterGuide;
$("guide-filter").onsubmit = (e) => e.preventDefault();
$("guide-filter").onreset = (event) => {
  event.preventDefault();
  $("guide-query").value = $("guide-role").value = "";
  filterGuide();
  $("guide-query").focus();
};
filterGuide();

const offerKinds = {
  level:"Level VIP", plan:"Harga & durasi", discount:"Diskon", voucher:"Voucher",
  bank:"Transfer bank", qris:"QRIS",
};
const units = {day:"hari",week:"minggu",month:"bulan",year:"tahun"};
const rupiah = (n) => Number(n).toLocaleString("id-ID",{style:"currency",currency:"IDR",minimumFractionDigits:2});
const calendar = (value) => new Date(value+"T00:00:00+07:00").toLocaleDateString("id-ID",{timeZone:"Asia/Jakarta",dateStyle:"long"});
const shop = (action,payload,target,reason) => request("console/manage",{action,payload,target,reason});
async function records(kind,target,page=1) {
  const result = await shop("store",{kind,page:String(page)},target);
  if (result.ok === false) throw Error();
  return result;
}
async function choices(kind,target) {
  const rows=[];
  for(let page=1;;page++){
    const result=await records(kind,target,page);
    rows.push(...(result.records||[]).filter(x=>x.enabled!==false));
    if(!result.more)return rows;
  }
}
function field(form,name,title,options,optional=false) {
  const label=document.createElement("label");
  label.append(title);
  const select=typeof options==="object";
  const el=document.createElement(select?"select":"input");
  el.name=name;
  el.required=!optional;
  if(select){
    for(const [key,value] of Object.entries(options))el.add(new Option(value,key));
  }else{
    el.type=options||"text";
    el.maxLength=100;
    if(el.type==="number"){el.min=1;el.step=1;}
    el.autocomplete="off";
  }
  label.append(el);
  form.append(label);
  return el;
}
function control(title,fn) {
  const btn=document.createElement("button");
  btn.type=fn?"button":"submit";
  btn.className=fn?"button secondary":"button";
  btn.textContent=title;
  if(fn)btn.onclick=fn;
  return btn;
}
function bundleSummary(lines) {
  if (!lines) return "";
  return JSON.parse(lines).map(x=>moduleLabels[x.module]+" "+(x.owned?"sudah dimiliki":rupiah(x.amount))).join(" · ");
}
function offerDetail(r) {
  switch(r.kind){
    case "plan":return [r.items?"Paket gabungan":moduleLabels[r.module],rupiah(r.price)+" / "+r.duration+" "+units[r.unit],r.tier||"Semua pengguna",
      r.trial_days?"Coba gratis "+r.trial_days+" hari":"",
      r.items?Object.entries(JSON.parse(r.items)).map(([key,value])=>moduleLabels[key]+" "+rupiah(value)).join(" · "):""].filter(Boolean).join(" · ");
    case "discount":case "voucher":return [r.percent+"%",moduleLabels[r.module]||"Semua modul",
      calendar(r.starts)+" – "+calendar(r.ends),r.quota?r.used+" dari "+r.quota+" penggunaan":"Tanpa kuota"].join(" · ");
    case "bank":case "qris":return [r.destination,r.key_ref,r.webhook,r.callback].filter(Boolean).join(" · ");
    default:return "Pilih level ini saat membuat paket khusus.";
  }
}
function settingsTable(section, prefix, kinds) {
  const panel=$("settings-table").content.cloneNode(true);
  for(const el of panel.querySelectorAll("[id]"))
    el.id=el.id==="offers"?prefix+"-rows":el.id.replace("offer-",prefix+"-");
  $(section).append(panel);
  const part=name=>$(prefix+"-"+name);
  const master=part("form"), kindPicker=part("kind");
  for(const key of kinds)kindPicker.add(new Option(offerKinds[key],key));
  if(section==="gateway"){
    kindPicker.closest("label").firstChild.textContent="Metode pembayaran";
    part("edit").querySelector("summary").textContent="Tambah metode pembayaran";
  }
  let offerPage=1, offerEpoch=0;
  async function offers(page=1) {
    const epoch=++offerEpoch, kind=kindPicker.value;
    const status=part("note");
    part("toggle").hidden=true;
    part("edit").open=false;
    master.replaceChildren();
    part("rows").replaceChildren();
    part("prev").disabled=part("next").disabled=true;
    part("page").textContent="";
    status.textContent="Memuat…";
    try{
      const result=await records(kind,undefined,page);
      const tiers=kind==="plan"?await choices("level"):[];
      if(epoch!==offerEpoch)return;
      offerPage=page;
      part("page").textContent="Halaman "+page;
      part("prev").disabled=page===1;
      part("next").disabled=!result.more;
      for(const r of result.records||[]){
        const toggle=control(r.enabled?"Nonaktifkan":"Aktifkan",()=>{
          part("edit").open=false;
          const form=part("toggle");
          form.reset();
          form.hidden=false;
          form.querySelector("h3").textContent=toggle.textContent+" "+r.label+" ("+r.code+")";
          form.elements.reason.focus();
          form.onsubmit=async e=>{
            e.preventDefault();
            form.hidden=true;
            await saveOffer("toggle_offer",{id:r.id,updated:r.updated},form.elements.reason.value.trim());
          };
        });
        row(part("rows").id,r.label+" · "+r.code,offerDetail(r),r.enabled?"Aktif":"Nonaktif",date(r.updated),toggle);
      }
      status.textContent=result.records?.length?"":"Belum ada data. Buka formulir di bawah untuk menambahkan.";
      const code=field(master,"code","Kode unik, misalnya EMAS01");
      code.pattern="[A-Za-z0-9_\\-]{2,32}";
      field(master,"label","Nama yang ditampilkan").minLength=2;
      if(kind==="plan"){
        const product=field(master,"module","Modul",{...moduleLabels,"bundle.basic":"Paket gabungan"});
        field(master,"tier","Akses VIP",{"":"Semua pengguna",...Object.fromEntries(tiers.map(t=>[t.code,t.label]))},true);
        const price=field(master,"price","Harga dalam rupiah","number");
        price.min=0;price.max=999999999999;
        const display=document.createElement("small");
        master.append(display);
        price.oninput=()=>display.textContent=rupiah(price.value);
        const trial=field(master,"trial_days","Coba gratis (hari, opsional)","number",true);
        trial.max=3650;
        trial.placeholder="Kosongkan jika tidak ada";
        const hint=document.createElement("small");
        master.append(hint);
        const parts=Object.entries(moduleLabels).map(([key,title])=>{
          const input=field(master,"part-"+key,"Harga "+title+" (Rp)","number",true);
          input.max=price.max;
          input.placeholder="Kosongkan jika tidak disertakan";
          return input;
        });
        function updateProduct(){
          const combo=product.value==="bundle.basic";
          trial.disabled=trial.parentElement.hidden=combo;
          price.readOnly=combo;
          hint.textContent=combo?"Isi harga minimal dua modul. Pilih satu edisi Keuangan saja. Modul yang sudah dimiliki tidak ditagih.":"Satu kali per Usaha untuk modul ini, tanpa tagihan otomatis.";
          for(const input of parts)input.disabled=input.parentElement.hidden=!combo;
          const chosen=parts.filter(p=>p.value);
          const valid=chosen.length>=2&&chosen.filter(p=>p.name.startsWith("part-finance.")).length<=1;
          parts[0].setCustomValidity(combo&&!valid?"Isi minimal dua harga dan pilih paling banyak satu edisi Keuangan.":"");
          if(combo)price.value=String(chosen.reduce((total,p)=>total+Number(p.value),0));
          price.oninput();
        }
        product.onchange=()=>{price.value="";updateProduct();};
        for(const input of parts)input.oninput=updateProduct;
        updateProduct();
        field(master,"duration","Lama sewa","number").max=3650;
        field(master,"unit","Satuan waktu",units);
      }
      if(["voucher","discount"].includes(kind)){
        field(master,"module","Berlaku untuk",{"":"Semua modul",...moduleLabels},true);
        field(master,"percent","Potongan (%)","number").max=100;
        const starts=field(master,"starts","Tanggal mulai (WIB)","date");
        const ends=field(master,"ends","Berlaku sampai (WIB)","date");
        starts.onchange=()=>ends.min=starts.value;
        if(kind==="voucher")field(master,"quota","Batas penggunaan total","number");
      }
      if(["bank","qris"].includes(kind)){
        field(master,"destination",kind==="bank"?"Bank, nomor rekening dan penerima":"Penyedia dan ID merchant QRIS").minLength=3;
        const ref=field(master,"key_ref","Nama variabel kunci (opsional). Jangan masukkan kunci asli.","text",true);
        ref.pattern="UMNIA_PAY_[A-Z0-9_]{2,64}";
        ref.placeholder="UMNIA_PAY_BANK01";
        for(const name of ["webhook","callback"]){
          const url=field(master,name,"URL HTTPS "+name+" tanpa token (opsional)","url",true);
          url.placeholder="https://contoh.id/"+name;
          url.maxLength=200;
        }
      }
      field(master,"reason","Alasan penambahan").minLength=3;
      master.append(control("Simpan "+offerKinds[kind]));
    }catch{
      if(epoch===offerEpoch)status.textContent="Data belum tersedia. Periksa sambungan lalu muat ulang.";
    }
  }
  async function saveOffer(action,payload,reason){
    const note=part("note");
    const current=offerEpoch;
    kindPicker.disabled=true;
    master.querySelector("button").disabled=true;
    try{
      const result=await shop(action,payload,undefined,reason);
      if(current!==offerEpoch)return;
      if(!result.ok){note.textContent="Belum disimpan. Periksa kode unik, tanggal dan isian Anda.";return;}
      part("edit").open=false;
      await offers(offerPage);
      if(current+1!==offerEpoch)return;
      note.textContent="Perubahan tersimpan.";
    }catch{if(current===offerEpoch)note.textContent="Hasil belum diketahui. Muat ulang sebelum mencoba kembali.";}
    finally{
      kindPicker.disabled=false;
      const btn=master.querySelector("button");
      if(btn)btn.disabled=false;
      if(location.hash==="#"+section)note.scrollIntoView({block:"center"});
    }
  }
  master.onsubmit=e=>{
    e.preventDefault();
    const {reason,...data}=Object.fromEntries(new FormData(master));
    if(data.module==="bundle.basic"){
      const items={};
      for(const key of Object.keys(moduleLabels)){
        const amount=data["part-"+key];
        if(amount)items[key]=Number(amount);
        delete data["part-"+key];
      }
      data.items=JSON.stringify(items);
    }
    if(!data.trial_days)delete data.trial_days;
    data.code=data.code.toUpperCase();
    saveOffer("create_offer",{kind:kindPicker.value,...data},reason.trim());
  };
  part("prev").onclick=()=>offers(offerPage-1);
  part("next").onclick=()=>offers(offerPage+1);
  part("toggle").querySelector('[type="button"]').onclick=()=>part("toggle").hidden=true;
  function openOffers(){
    part("toggle").hidden=true;
    part("edit").open=false;
    offerEpoch++;
    if(!billingOnly&&location.hash==="#"+section&&csrf)offers();
  }
  kindPicker.onchange=openOffers;
  part("refresh").onclick=openOffers;
  window.addEventListener("hashchange",openOffers);
  openOffers();
}
// Browser-only training. Never submit these examples to the management broker.
function paymentDemo(){
  const method=$("demo-method"), scenario=$("demo-case");
  const due=12000;
  const order=()=>method.value==="bank"?"BANK-001":"QRIS-001";
  function clear(){
    $("demo-invoice").textContent="Tagihan contoh "+order()+" · "+rupiah(due)+" · Stok sederhana selama 1 bulan";
    $("demo-rows").replaceChildren();
    $("demo-log").hidden=true;
    $("demo-result").textContent="";
  }
  function reset(){
    method.selectedIndex=scenario.selectedIndex=0;
    clear();
  }
  method.onchange=scenario.onchange=clear;
  $("demo-reset").onclick=reset;
  $("demo-run").onclick=()=>{
    clear();
    const choice=scenario.value;
    const event={
      reference:choice==="wrong"?order().replace("001","002"):order(),
      amount:choice==="short"?due-5000:choice==="pending"?0:due,
      status:choice==="pending"?"Menunggu":"Lunas",
    };
    let paid=false;
    for(let n=1;n<=(choice==="duplicate"?2:1);n++){
      let result;
      if(event.status!=="Lunas")result="Tunggu konfirmasi lunas.";
      else if(choice==="expired")result="Tagihan sudah berakhir. Periksa pembayaran secara manual.";
      else if(event.reference!==order())result="Nomor pesanan tidak cocok. Periksa bukti.";
      else if(event.amount!==due)result="Pembayaran kurang "+rupiah(due-event.amount)+".";
      else if(paid)result="Notifikasi berulang diabaikan.";
      else{
        paid=true;
        result="Nomor pesanan dan nominal cocok.";
      }
      row("demo-rows",n+" · "+event.status,event.reference,rupiah(event.amount),result);
    }
    $("demo-log").hidden=false;
    $("demo-result").textContent=paid?"Simulasi berhasil. Satu bukti pembayaran contoh senilai "+rupiah(due)+".":"Simulasi selesai. Belum ada bukti pembayaran yang diterbitkan.";
  };
  window.addEventListener("hashchange",()=>{
    if(location.hash!=="#gateway"){
      $("payment-demo").open=false;
      reset();
    }
  });
  reset();
}
if(!billingOnly){
  paymentDemo();
  settingsTable("commerce","offer",["level","plan","discount","voucher"]);
  settingsTable("gateway","gateway",["bank","qris"]);
}

let memberEpoch=0;
async function memberPanel(item,mode,page=1){
  const epoch=++memberEpoch, form=$("member-form"), status=$("member-note");
  const box=$("member-panel");
  box.hidden=false;
  $("member-title").textContent=mode+" · "+item.label;
  status.textContent="Memuat…";
  form.replaceChildren();
  form.onsubmit=form.oninput=null;
  $("member-close").disabled=false;
  $("receipt-body").replaceChildren();
  $("receipt-table").hidden=true;
  $("order-table").hidden=true;
  $("order-body").replaceChildren();
  box.scrollIntoView({block:"start"});
  try{
    if(mode==="Pesanan"){
      const data=await records("orders",item.id,page);
      if(epoch!==memberEpoch)return;
      const pick=r=>{
        form.replaceChildren();
        const creditInfo=r.applied==null?"":" · Kredit dipakai "+rupiah(r.applied)+" · Sisa kredit "+rupiah(r.remaining);
        const change=r.previous?" · Beralih dari "+moduleLabels[r.previous]+" · Nilai sisa "+rupiah(r.credit)+" · Setujui sebelum "+date(r.quote_until):"";
        const summary=r.label+" · "+(bundleSummary(r.lines)||moduleLabels[r.module]||r.module)+" · "+r.code+" · "+r.destination+" · "+r.reference+" · "+rupiah(r.amount)+creditInfo+change;
        status.textContent=summary+(Number(r.amount)?". Cocokkan dengan uang masuk sebelum menyetujui.":". Tidak perlu transfer.");
        const decision=field(form,"decision","Keputusan",{"":"Pilih keputusan",approve:r.previous?"Setujui perubahan edisi":"Setujui pembayaran",reject:"Tolak pengajuan"});
        const reason=field(form,"reason","Catatan pemeriksaan");
        reason.minLength=3;
        const submit=control("Periksa keputusan");
        form.append(submit,control("Kembali",()=>memberPanel(item,mode,page)));
        let confirmed=false;
        form.oninput=()=>{confirmed=false;submit.textContent="Periksa keputusan";};
        form.onsubmit=async e=>{
          e.preventDefault();
          if(submit.disabled||reason.value.trim().length<3||!decision.value)return;
          const approve=decision.value==="approve";
          if(!confirmed){
            confirmed=true;
            submit.textContent=approve?(Number(r.amount)?"Konfirmasi uang diterima":"Konfirmasi tanpa transfer"):"Konfirmasi penolakan";
            return;
          }
          for(const el of box.querySelectorAll("button,input,select"))el.disabled=true;
          try{
            const result=await shop("review_order",{id:r.id,revision:r.revision,decision:decision.value},item.id,reason.value.trim());
            if(epoch!==memberEpoch)return;
            const approved=r.previous?"Edisi telah berubah. Periksa sisa kredit di Langganan modul.":"Hak langganan sudah diberikan.";
            status.textContent=result.ok?(approve?approved:"Pengajuan ditolak. Pembayaran tidak dicatat."):"Belum diproses. Periksa batas persetujuan, paket, masa promo, dan riwayat pembayaran.";
            $("users-search").requestSubmit();
          }catch{
            if(epoch===memberEpoch)status.textContent="Hasil belum diketahui. Periksa Pesanan dan Riwayat sebelum mengulang.";
          }finally{
            if(epoch===memberEpoch){
              $("member-close").disabled=false;
              $("order-table").hidden=true;
              form.replaceChildren(control("Muat ulang pesanan",()=>memberPanel(item,mode)));
            }
          }
        };
        decision.focus();
      };
      for(const r of data.records||[])
        row("order-body",r.label+" · "+(bundleSummary(r.lines)||moduleLabels[r.module]||r.module)+" · "+r.code,r.reference+" · "+r.destination,rupiah(r.amount),date(r.updated),control("Periksa",()=>pick(r)));
      $("order-table").hidden=!data.records?.length;
      status.textContent=data.records?.length?"Menunggu pemeriksaan · Halaman "+page:"Tidak ada pesanan menunggu pada halaman ini.";
      if(page>1)form.append(control("Sebelumnya",()=>memberPanel(item,mode,page-1)));
      if(data.more)form.append(control("Berikutnya",()=>memberPanel(item,mode,page+1)));
      return;
    }
    if(mode==="Riwayat"){
      const data=await records("receipts",item.id,page);
      if(epoch!==memberEpoch)return;
      for(const r of data.records||[])row("receipt-body",r.label,bundleSummary(r.lines)||moduleLabels[r.module],r.reference+" · "+r.destination,rupiah(r.amount),date(r.paid_at),date(r.valid_until));
      $("receipt-table").hidden=!data.records?.length;
      status.textContent=data.records?.length?"Halaman "+page:"Belum ada pembayaran sewa modul.";
      if(page>1)form.append(control("Sebelumnya",()=>memberPanel(item,mode,page-1)));
      if(data.more)form.append(control("Berikutnya",()=>memberPanel(item,mode,page+1)));
      return;
    }
    const vip=mode==="Atur VIP";
    const all=await Promise.all((vip?["level"]:["businesses","plan","bank","qris","discount","voucher"]).map(k=>choices(k,item.id)));
    if(epoch!==memberEpoch)return;
    status.textContent="";
    if(vip){
      const tiers=all[0];
      const level=field(form,"tier","Level VIP",{"":"Tanpa VIP",...Object.fromEntries(tiers.map(t=>[t.code,t.label]))},true);
      level.value=item.vip||"";
      const end=field(form,"ends","Berlaku sampai (WIB)","date");
      end.value=item.vip_until||"";
      level.onchange=()=>end.disabled=!level.value;
      level.onchange();
    }else{
      const [businesses,plans,banks,qris,discounts,vouchers]=all;
      const visible=plans.filter(p=>!p.tier||p.tier===item.vip).sort((a,b)=>Number(!!a.tier)-Number(!!b.tier));
      if(!businesses.length||!visible.length||!banks.length&&!qris.length){
        status.textContent=!businesses.length?"Akun ini belum memiliki Usaha.":"Minta Admin memeriksa paket di Harga & Promo dan metode aktif di Payment Gateway.";
        return;
      }
      const options=(rows,details=false)=>Object.fromEntries(rows.map(r=>[r.id,r.label+" · "+(r.code||r.id.slice(0,8))+(details?" · "+offerDetail(r):"")]));
      field(form,"workspace","Usaha milik pengguna",options(businesses));
      field(form,"id","Paket sewa modul",visible[0].tier?{"":"Pilih paket VIP",...options(visible,true)}:options(visible,true));
      field(form,"channel","Metode pembayaran",options([...banks,...qris]));
      field(form,"promo","Diskon atau voucher (opsional)",{"":"Tanpa potongan",...options([...discounts,...vouchers],true)},true);
      const reference=field(form,"reference","Nomor bukti pembayaran unik");
      reference.pattern="[a-zA-Z0-9._\\/\\-]{3,80}";
      reference.maxLength=80;
    }
    field(form,"reason","Alasan atau catatan pemeriksaan").minLength=3;
    const review=document.createElement("p"), submit=control("Periksa");
    form.append(review,submit);
    let confirmation=null, revision=0;
    form.oninput=()=>{
      revision++;
      confirmation=null;
      review.textContent="";
      submit.textContent="Periksa";
    };
    form.onsubmit=async e=>{
      e.preventDefault();
      if(submit.disabled)return;
      const {reason,...payload}=Object.fromEntries(new FormData(form));
      if(!payload.promo)delete payload.promo;
      if(reason.trim().length<3){status.textContent="Isi alasan minimal tiga karakter.";return;}
      const snapshot=JSON.stringify({reason,payload});
      submit.disabled=true;
      try{
        if(confirmation?.snapshot!==snapshot){
          let amount,version;
          if(vip){
            review.textContent=payload.tier?"Tetapkan "+payload.tier+" sampai "+calendar(payload.ends)+"?":"Hapus level VIP pengguna ini?";
          }else{
            const before=revision;
            const quote=await shop("quote",payload,item.id);
            if(epoch!==memberEpoch||revision!==before)return;
            const detail=quote.records?.[0];
            if(!detail){review.textContent="Periksa VIP, masa promo dan kuota. Akses lama tanpa batas tidak dapat ditimpa.";return;}
            amount=String(detail.amount);
            version=detail.revision;
            if(detail.previous){review.textContent="Minta Pemilik mengajukan perubahan edisi dari Langganan modul, lalu periksa pengajuannya.";return;}
            const payment=Number(amount)?"Pastikan "+rupiah(amount)+" sudah diterima untuk ":"Tanpa transfer untuk ";
            review.textContent=(detail.applied?"Kredit terpakai "+rupiah(detail.applied)+". ":"")+payment+(bundleSummary(detail.lines)||moduleLabels[detail.module])+". Perkiraan masa sewa sampai "+date(detail.valid_until)+". Catatan ini permanen.";
          }
          confirmation={snapshot,amount,version};
          submit.textContent=vip?"Simpan level":"Konfirmasi pembayaran";
          return;
        }
        payload.revision=vip?item.vip_revision:confirmation.version;
        if(!vip)payload.amount=confirmation.amount;
        const result=await shop(vip?"set_vip":"pay",payload,item.id,reason.trim());
        if(epoch!==memberEpoch)return;
        if(result.ok){
          status.textContent=vip?"Level tersimpan.":"Pembayaran tercatat. Pemilik dapat mengaktifkan modul di Usaha.";
          form.replaceChildren();
          $("users-search").requestSubmit();
        }else{
          review.textContent="Belum tersimpan. Periksa data, nomor bukti, kuota dan tanggal.";
          confirmation=null;
          submit.textContent="Periksa";
        }
      }catch{
        status.textContent="Hasil belum diketahui. Periksa riwayat sebelum mengulangi tindakan.";
        confirmation=null;
        submit.textContent="Periksa";
      }finally{submit.disabled=false;}
    };
  }catch{
    if(epoch===memberEpoch)status.textContent="Data belum dapat dimuat. Periksa sambungan ke UMNIA.";
  }
}
function closeMember(){
  memberEpoch++;
  $("member-panel").hidden=true;
  $("member-form").replaceChildren();
}
$("member-close").onclick=closeMember;
window.addEventListener("hashchange",closeMember);

let catalogPage=1;
async function loadCatalog(page=1){
  const note=$("catalog-note");
  $("catalog-prev").disabled=$("catalog-next").disabled=true;
  $("catalog-list").replaceChildren();
  try{
    const data=await records("catalog",undefined,page);
    catalogPage=page;
    for(const r of data.records||[])
      row("catalog-list",r.label+" · "+r.module,r.release,r.enabled?"Tersedia":"Pratinjau",date(r.updated));
    $("catalog-prev").disabled=page===1;
    $("catalog-next").disabled=!data.more;
    note.textContent="Halaman "+page;
  }catch{note.textContent="Gagal memuat katalog. Buka kembali untuk mencoba lagi.";}
}
$("module-catalog").ontoggle=e=>{if(e.target.open&&!billingOnly)loadCatalog();};
$("catalog-prev").onclick=()=>loadCatalog(catalogPage-1);
$("catalog-next").onclick=()=>loadCatalog(catalogPage+1);
$("catalog-form").onsubmit=async e=>{
  e.preventDefault();
  const form=e.target, btn=form.querySelector("button"), note=$("catalog-note");
  const {reason,...payload}=Object.fromEntries(new FormData(form));
  btn.disabled=true;
  try{
    const result=await shop("register_module",payload,undefined,reason.trim());
    if(result.ok){
      form.reset();
      await loadCatalog();
      note.textContent="Modul terdaftar sebagai pratinjau.";
    }else note.textContent="Periksa isian dan pastikan kode modul belum terdaftar.";
  }catch{note.textContent="Hasil belum diketahui. Periksa katalog sebelum mengulangi.";}
  finally{btn.disabled=false;note.scrollIntoView({block:"center"});}
};
