const login = document.querySelector("#login");
const logout = document.querySelector("#logout");
const identity = document.querySelector("#identity");
const status = document.querySelector("#status");
const expires = document.querySelector("#expires");
const report = document.querySelector("#report");
const panel = document.querySelector("#key-loss");
const revoke = document.querySelector("#revoke");
const cancel = document.querySelector("#cancel");
let csrf;

function showKeyLoss(open) {
  panel.hidden = !open;
  report.hidden = open;
  report.setAttribute("aria-expanded", String(open));
}
const request = (path, options = {}) => fetch(path, {
  credentials: "same-origin", cache: "no-store", redirect: "error", ...options,
});

function signedOut(message) {
  csrf = undefined;
  identity.hidden = true;
  showKeyLoss(false);
  for (const field of identity.querySelectorAll("#name, #principal, #role, time")) field.textContent = "";
  expires.removeAttribute("datetime");
  login.hidden = false;
  login.disabled = false;
  status.textContent = message;
}

async function showSession() {
  const response = await request("/auth/session");
  if (response.status === 401) {
    signedOut("");
    return;
  }
  if (!response.ok) throw Error();
  const info = await response.json();
  csrf = response.headers.get("X-CSRF-Token");
  document.querySelector("#name").textContent = info.display_label;
  document.querySelector("#principal").textContent = info.principal_id;
  document.querySelector("#role").textContent = info.platform_role;
  expires.dateTime = info.expires_at;
  expires.textContent = new Date(info.expires_at).toLocaleString("id-ID");
  login.hidden = true;
  identity.hidden = false;
  status.textContent = "";
  logout.focus();
}

login.onclick = async () => {
  login.disabled = true;
  status.textContent = "Ikuti permintaan verifikasi kunci keamanan di browser.";
  try {
    const options = await request("/auth/login/options", {method: "POST"});
    if (options.status === 429) {
      status.textContent = "Tunggu sebentar sebelum mencoba masuk kembali.";
      return;
    }
    if (!options.ok) throw Error();
    const credential = await navigator.credentials.get({
      publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(await options.json()),
    });
    const response = await request("/auth/login/finish", {
      method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(credential.toJSON()),
    });
    if (response.status !== 204) throw Error();
    await showSession();
  } catch {
    signedOut("Belum berhasil masuk. Periksa kunci keamanan dan coba lagi.");
  } finally {
    login.disabled = false;
  }
};
report.onclick = () => {
  showKeyLoss(true);
  status.textContent = "";
  cancel.focus();
};
cancel.onclick = () => {
  showKeyLoss(false);
  status.textContent = "";
  report.focus();
};
revoke.onclick = async () => {
  if (!csrf || revoke.disabled) return;
  const sessionCSRF = csrf;
  revoke.disabled = cancel.disabled = logout.disabled = true;
  let submitted = false;
  try {
    const headers = {"X-CSRF-Token": sessionCSRF};
    const options = await request("/auth/key-loss/options", {method: "POST", headers});
    if (csrf !== sessionCSRF) return;
    if (options.status === 403) {
      status.textContent = "Pencabutan memerlukan sesi aktif dan dua kunci terdaftar. Jika hanya satu kunci yang tersisa, hubungi operator pemulihan lokal.";
      return;
    }
    if (!options.ok) throw Error();
    const assertion = await navigator.credentials.get({
      publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(await options.json()),
    });
    if (csrf !== sessionCSRF) return;
    const body = JSON.stringify(assertion.toJSON());
    submitted = true;
    const response = await request("/auth/key-loss/finish", {
      method: "POST", headers: {...headers, "Content-Type": "application/json"}, body,
    });
    if (csrf !== sessionCSRF) return;
    if (response.status === 403) {
      status.textContent = "Verifikasi ditolak. Periksa sesi dan kunci yang Anda gunakan untuk masuk.";
      return;
    }
    if (response.status !== 204) throw Error();
    signedOut("Kunci yang hilang sudah dicabut. Semua sesi Admin Anda berakhir.");
    login.focus();
  } catch {
    if (csrf !== sessionCSRF) return;
    if (submitted) {
      showKeyLoss(false);
      status.textContent = "Hasil pencabutan belum terkonfirmasi. Minta operator lokal memeriksa catatan pencabutan sebelum mencoba lagi.";
      report.focus();
    } else {
      status.textContent = "Verifikasi belum selesai. Hubungkan kunci yang Anda gunakan untuk masuk, lalu coba lagi.";
    }
  } finally {
    revoke.disabled = cancel.disabled = logout.disabled = false;
  }
};
logout.onclick = async () => {
  report.disabled = revoke.disabled = cancel.disabled = logout.disabled = true;
  try {
    const response = await request("/auth/logout", {method: "POST", headers: {"X-CSRF-Token": csrf}});
    if (response.status !== 204) throw Error();
    signedOut("Anda sudah keluar.");
    login.focus();
  } catch {
    status.textContent = "Keluar belum terkonfirmasi. Coba lagi.";
  } finally {
    report.disabled = revoke.disabled = cancel.disabled = logout.disabled = false;
  }
};
window.addEventListener("pagehide", () => signedOut(""));
window.addEventListener("pageshow", () => {
  showSession().catch(() => signedOut("Status sesi belum terkonfirmasi. Muat ulang halaman untuk memeriksa kembali."));
});
