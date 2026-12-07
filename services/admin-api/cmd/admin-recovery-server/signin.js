const login = document.querySelector("#login");
const logout = document.querySelector("#logout");
const identity = document.querySelector("#identity");
const status = document.querySelector("#status");
const expires = document.querySelector("#expires");
let csrf;
const request = (path, options = {}) => fetch(path, {
  credentials: "same-origin", cache: "no-store", redirect: "error", ...options,
});

function signedOut(message) {
  csrf = undefined;
  identity.hidden = true;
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
logout.onclick = async () => {
  logout.disabled = true;
  try {
    const response = await request("/auth/logout", {method: "POST", headers: {"X-CSRF-Token": csrf}});
    if (response.status !== 204) throw Error();
    signedOut("Anda sudah keluar.");
    login.focus();
  } catch {
    status.textContent = "Keluar belum terkonfirmasi. Coba lagi.";
  } finally {
    logout.disabled = false;
  }
};
window.addEventListener("pagehide", () => signedOut(""));
window.addEventListener("pageshow", () => {
  showSession().catch(() => signedOut("Status sesi belum terkonfirmasi. Muat ulang halaman untuk memeriksa kembali."));
});
