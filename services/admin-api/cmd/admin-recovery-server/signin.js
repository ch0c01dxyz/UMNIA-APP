const login = document.querySelector("#login");
const passwordForm = document.querySelector("#password-form");
const passwordLogin = document.querySelector("#password-login");
const password = document.querySelector("#password");
const account = document.querySelector("#account");
const operatorRecovery = document.querySelector("#operator-recovery");
const logout = document.querySelector("#logout");
const identity = document.querySelector("#identity");
const status = document.querySelector("#status");
const expires = document.querySelector("#expires");
const report = document.querySelector("#report");
const panel = document.querySelector("#key-loss");
const revoke = document.querySelector("#revoke");
const cancel = document.querySelector("#cancel");
const replacement = document.querySelector("#replacement");
const replacementEligible = document.querySelector("#replacement-eligible");
const replacementIneligible = document.querySelector("#replacement-ineligible");
const replacementStart = document.querySelector("#replacement-start");
const replacementStatus = document.querySelector("#replacement-status");
const REPLACEMENT_FAILED = "Kunci pengganti belum berhasil ditambahkan. Siapkan kedua kunci, lalu coba lagi.";
const retentionOpen = document.querySelector("#retention-open");
const retentionForm = document.querySelector("#retention-form");
const retentionPeriod = document.querySelector("#retention-period");
const retentionCustom = document.querySelector("#retention-custom");
const retentionDays = document.querySelector("#retention-days");
const retentionSave = document.querySelector("#retention-save");
const retentionStatus = document.querySelector("#retention-status");
let csrf;
// Notices receive focus on state changes, so they must be programmatically focusable.
status.tabIndex = replacementStatus.tabIndex = replacementIneligible.tabIndex = -1;

function showKeyLoss(open) {
  panel.hidden = !open;
  report.hidden = open;
  report.setAttribute("aria-expanded", String(open));
}
function showReplacement(open) {
  replacement.hidden = !open;
  replacementEligible.hidden = false;
  replacementIneligible.hidden = true;
  replacementStatus.textContent = "";
}
function setBusy(busy) {
  for (const button of [logout, report, revoke, cancel, replacementStart]) button.disabled = busy;
}
function replacementNotice(message) {
  replacementStatus.textContent = message;
  replacementStatus.focus();
}
const request = (path, options = {}) => fetch(path, {
  credentials: "same-origin", cache: "no-store", redirect: "error", ...options,
});

function signedOut(message) {
  csrf = undefined;
  identity.hidden = true;
  retentionForm.hidden = true;
  retentionForm.reset();
  retentionCustom.hidden = retentionDays.disabled = true;
  retentionStatus.textContent = "";
  retentionOpen.setAttribute("aria-expanded", "false");
  retentionOpen.textContent = "Atur masa simpan cadangan";
  retentionOpen.disabled = false;
  showKeyLoss(false);
  showReplacement(false);
  for (const field of identity.querySelectorAll("#name, #principal, #role, time")) field.textContent = "";
  expires.removeAttribute("datetime");
  operatorRecovery.hidden = true;
  passwordForm.hidden = false;
  password.value = "";
  passwordLogin.disabled = false;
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
  const billing = info.platform_role === "BILLING_STAFF";
  document.querySelector("#role").textContent = billing ? "Staf pembayaran" : "Admin utama";
  document.querySelector("#retention").hidden = billing;
  expires.dateTime = info.expires_at;
  expires.textContent = new Date(info.expires_at).toLocaleString("id-ID");
  login.hidden = true;
  identity.hidden = false;
  passwordForm.hidden = true;
  password.value = "";
  report.hidden = !!info.password_key;
  operatorRecovery.hidden = !info.password_key;
  showReplacement(!info.password_key);
  status.textContent = "";
  logout.focus();
}

retentionPeriod.onchange = () => {
  retentionCustom.hidden = retentionDays.disabled = retentionPeriod.value !== "custom";
};
async function requestRetention(days) {
  const sessionCSRF = csrf;
  if (!sessionCSRF || retentionOpen.disabled) return;
  retentionOpen.disabled = retentionSave.disabled = retentionPeriod.disabled = true;
  retentionDays.disabled = true;
  const saving = days !== undefined;
  retentionStatus.textContent = saving ? "Menyimpan…" : "Memuat masa simpan…";
  try {
    const response = await request("/auth/backup-retention", saving ? {
      method: "POST", headers: {"X-CSRF-Token": sessionCSRF, "Content-Type": "application/json"},
      body: JSON.stringify({days}),
    } : {});
    if (sessionCSRF !== csrf) return;
    if (response.status === 401) {
      signedOut("Sesi Admin berakhir. Masuk lagi untuk mengatur cadangan.");
      login.focus();
      return;
    }
    if (!response.ok) throw Error();
    const policy = await response.json();
    if (sessionCSRF !== csrf) return;
    if (!Number.isInteger(policy.days) || policy.days < 1 || policy.days > 2147483647) throw Error();
    retentionPeriod.value = [7, 30, 90].includes(policy.days) ? String(policy.days) : "custom";
    retentionDays.value = retentionPeriod.value === "custom" ? String(policy.days) : "";
    retentionForm.hidden = false;
    retentionOpen.setAttribute("aria-expanded", "true");
    retentionOpen.textContent = "Muat ulang masa simpan";
    retentionStatus.textContent = saving ? "Masa simpan tersimpan: " + policy.days + " hari." : "";
  } catch {
    if (sessionCSRF !== csrf) return;
    retentionStatus.textContent = saving
      ? "Penyimpanan belum terkonfirmasi. Muat ulang masa simpan untuk memeriksa hasilnya."
      : "Masa simpan belum dapat dimuat. Coba lagi.";
  } finally {
    if (sessionCSRF === csrf) {
      retentionOpen.disabled = retentionSave.disabled = retentionPeriod.disabled = false;
      retentionPeriod.onchange();
    }
  }
}
retentionOpen.onclick = () => requestRetention();
retentionForm.onsubmit = event => {
  event.preventDefault();
  requestRetention(retentionPeriod.value === "custom" ? retentionDays.valueAsNumber : Number(retentionPeriod.value));
};

async function signIn(withPassword) {
  const base = withPassword ? "/auth/password-key/" : "/auth/login/";
  passwordLogin.disabled = true;
  login.disabled = true;
  status.textContent = "Ikuti permintaan verifikasi kunci keamanan di browser.";
  try {
    const init = {method: "POST"};
    if (withPassword) {
      init.headers = {"Content-Type": "application/json"};
      init.body = JSON.stringify({account: account.value, password: password.value});
      password.value = "";
    }
    const options = await request(base + "options", init);
    if (options.status === 429) {
      status.textContent = "Tunggu sebentar sebelum mencoba masuk kembali.";
      return;
    }
    if (!options.ok) throw Error();
    const credential = await navigator.credentials.get({
      publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(await options.json()),
    });
    const response = await request(base + "finish", {
      method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(credential.toJSON()),
    });
    if (response.status !== 204) throw Error();
    await showSession();
  } catch {
    signedOut(withPassword ? "Belum berhasil masuk. Periksa nama akun, kata sandi, dan YubiKey Anda." : "Belum berhasil masuk. Periksa kunci keamanan dan coba lagi.");
  } finally {
    login.disabled = false;
    passwordLogin.disabled = false;
  }
}
login.onclick = () => signIn(false);
passwordForm.onsubmit = event => {
  event.preventDefault();
  if (!passwordLogin.disabled) signIn(true);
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
  revoke.disabled = cancel.disabled = logout.disabled = replacementStart.disabled = true;
  let submitted = false;
  try {
    const headers = {"X-CSRF-Token": sessionCSRF};
    const options = await request("/auth/key-loss/options", {method: "POST", headers});
    if (csrf !== sessionCSRF) return;
    if (options.status === 403) {
      status.textContent = "Pencabutan memerlukan sesi aktif dan kunci yang masih terdaftar. Jika YubiKey Anda hilang, hubungi operator pemulihan lokal.";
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
    revoke.disabled = cancel.disabled = logout.disabled = replacementStart.disabled = false;
  }
};
const replacementOptions = async (response) => {
  if (!response.ok) throw Error();
  return response.json();
};
const postReplacement = (step, headers, credential) => request("/auth/replacement/" + step, {
  method: "POST", headers: {...headers, "Content-Type": "application/json"}, body: JSON.stringify(credential.toJSON()),
});

// Proves the held key, registers the new key and returns its assertion for /finish;
// undefined means the session changed underneath the ceremony.
async function replacementCeremonies(headers, options, current) {
  if (!current()) return undefined;
  replacementNotice("Verifikasi kunci yang Anda pegang…");
  const held = await navigator.credentials.get({publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options)});
  if (!current()) return undefined;
  const creation = await replacementOptions(await postReplacement("authorize", headers, held));
  if (!current()) return undefined;
  replacementNotice("Daftarkan kunci baru…");
  const key = await navigator.credentials.create({publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(creation)});
  if (!current()) return undefined;
  const proof = await replacementOptions(await postReplacement("register", headers, key));
  if (!current()) return undefined;
  replacementNotice("Verifikasi kunci baru…");
  const assertion = await navigator.credentials.get({publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(proof)});
  return current() ? assertion : undefined;
}
function showReplacementIneligible() {
  replacementStatus.textContent = "";
  replacementEligible.hidden = true;
  replacementIneligible.hidden = false;
  replacementIneligible.focus();
}
replacementStart.onclick = async () => {
  if (!csrf || replacementStart.disabled) return;
  const sessionCSRF = csrf;
  const current = () => csrf === sessionCSRF;
  const headers = {"X-CSRF-Token": sessionCSRF};
  setBusy(true);
  let submitted = false;
  try {
    const options = await request("/auth/replacement/options", {method: "POST", headers});
    if (!current()) return;
    if (options.status === 403) {
      showReplacementIneligible();
      return;
    }
    const assertion = await replacementCeremonies(headers, await replacementOptions(options), current);
    if (!assertion) return;
    submitted = true;
    const response = await postReplacement("finish", headers, assertion);
    if (!current()) return;
    // A 403 is a definitive refusal that changed no keys or sessions; the retry restarts from options.
    if (response.status === 403) submitted = false;
    if (response.status !== 204) throw Error();
    signedOut("Kunci pengganti terverifikasi. Semua sesi telah berakhir; masuk lagi dengan salah satu kunci.");
    status.focus();
  } catch {
    if (!current()) return;
    if (!submitted) {
      replacementNotice(REPLACEMENT_FAILED);
      return;
    }
    replacementEligible.hidden = true;
    replacementNotice("Hasil belum dapat dipastikan. Muat ulang halaman untuk memeriksa apakah kunci baru sudah aktif.");
  } finally {
    setBusy(false);
  }
};
logout.onclick = async () => {
  report.disabled = revoke.disabled = cancel.disabled = logout.disabled = replacementStart.disabled = true;
  try {
    const response = await request("/auth/logout", {method: "POST", headers: {"X-CSRF-Token": csrf}});
    if (response.status !== 204) throw Error();
    signedOut("Anda sudah keluar.");
    const channel = new BroadcastChannel("umnia-admin-session");
    channel.postMessage("logout");
    channel.close();
    login.focus();
  } catch {
    status.textContent = "Keluar belum terkonfirmasi. Coba lagi.";
  } finally {
    report.disabled = revoke.disabled = cancel.disabled = logout.disabled = replacementStart.disabled = false;
  }
};
window.addEventListener("pagehide", () => signedOut(""));
window.addEventListener("pageshow", () => {
  showSession().catch(() => signedOut("Status sesi belum terkonfirmasi. Muat ulang halaman untuk memeriksa kembali."));
});
