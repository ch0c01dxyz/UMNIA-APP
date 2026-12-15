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
  values.forEach((value) => {
    const td = tr.insertCell();
    td.append(value);
  });
  return tr;
}
async function audit() {
  try {
    const events = await request("console/audit");
    $("audit-body").replaceChildren();
    for (const e of events)
      row(
        "audit-body",
        date(e.recorded_at),
        e.actor,
        e.action === "other_sessions_revoked"
          ? "Mengakhiri sesi lain"
          : e.action.replaceAll("_", " "),
        e.outcome === "success" ? "Berhasil" : "Gagal",
        e.correlation_id,
      );
    if (!events.length)
      row("audit-body", "Belum ada aktivitas.").cells[0].colSpan = 5;
  } catch {
    $("audit-body").replaceChildren();
    row(
      "audit-body",
      "Riwayat gagal dimuat. Coba muat ulang.",
    ).cells[0].colSpan = 5;
  }
}
$("audit-refresh").onclick = audit;
function save(key, value) {
  return request("console/settings", { key, value });
}
function directory(operators) {
  $("operators-body").replaceChildren();
  if (!operators.length)
    row(
      "operators-body",
      "Belum ada akun operator pemulihan.",
    ).cells[0].colSpan = 4;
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
      name,
      actions,
    );
  }
}
function policy(value) {
  savedPolicy = value;
  $("download").disabled = !value;
  $("ai-state").textContent = value
    ? value.enabled
      ? "Diizinkan"
      : "Nonaktif"
    : "Belum diatur";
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
  for (const a of data.admins || [])
    row(
      "admins",
      a.display_label,
      {
        active: "Aktif",
        disabled: "Nonaktif",
        pending: "Menunggu pendaftaran",
      }[a.status],
      String(a.credentials),
      date(a.created_at),
    );
  enrollmentList(data.requests);
  directory(data.operators || []);
  policy(data.ai_router);
  $("ai-enabled").checked = !!savedPolicy?.enabled;
  $("ai-base-url").value = savedPolicy?.base_url || "http://localhost:20127/v1";
  $("ai-model").value = savedPolicy?.model || "bansosmontera/glm-5.3-flash";
  $("ai-form").querySelector("button").disabled = false;
}
function retention(days) {
  $("retention").value = days;
  $("backup-state").textContent = days + " hari";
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
        await save("ai_router", value);
        policy(value);
        status.textContent =
          "Kebijakan tersimpan. Unduh dan pasang berkas untuk menerapkannya.";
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
$("notice").className = "loading";
try {
  const info = await request("session");
  $("operator-name").textContent = $("access-name").textContent =
    info.display_label;
  $("operator-role").textContent = $("access-role").textContent = "Admin utama";
  scheduleExpiry(info);
  await Promise.all([
    settings(),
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
