export function bindKeys(getToken, initial, forgetToken, prefix = initial ? "/enrollment" : "") {
  const check = document.querySelector("#check");
  const result = document.querySelector("#result");
  const registration = document.querySelector("#registration");
  const register = document.querySelector("#register");
  const prove = document.querySelector("#prove");
  const activate = initial ? document.querySelector("#activate") : null;
  const step = document.querySelector("#key-step");
  const passwordForm = document.querySelector("#set-password");
  const password = document.querySelector("#new-password");
  let singleKey = false;
  let saved = 0;
  let primaryProved = false;
  let generation = 0;
  const sessionName = initial ? "pendaftaran" : "pemulihan";
  async function post(bearer, path, credential) {
    const headers = {Authorization: "Bearer " + bearer};
    if (credential) headers["Content-Type"] = "application/json";
    const response = await fetch(prefix + path, {method: "POST", headers, credentials: "omit",
      redirect: "error", body: credential && JSON.stringify(credential)});
    if (!response.ok) throw Error();
    return response;
  }
  register.onclick = async () => {
    register.disabled = true;
    check.disabled = true;
    let sending = false;
    const bearer = getToken();
    const attempt = generation;
    try {
      result.textContent = "Ikuti petunjuk kunci keamanan di browser.";
      const options = await (await post(bearer, "/registration/options")).json();
      const key = await navigator.credentials.create({
        publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options),
      });
      if (attempt !== generation) return;
      const response = key.toJSON();
      sending = true;
      await post(bearer, "/registration/finish", response);
      if (attempt !== generation) return;
      saved++;
      if (singleKey) {
        register.hidden = true;
        prove.hidden = false;
        step.textContent = "Sentuh kembali YubiKey saat browser meminta verifikasi.";
        result.textContent = "Kunci tersimpan.";
      } else if (saved === 1) {
        step.textContent = "Lepas kunci utama, lalu hubungkan kunci cadangan yang berbeda.";
        register.textContent = "Daftarkan kunci cadangan";
        result.textContent = "Kunci utama tersimpan.";
      } else {
        register.hidden = true;
        step.textContent = "Lepas kunci cadangan, lalu hubungkan kembali kunci utama untuk verifikasi.";
        result.textContent = "Kedua kunci tersimpan.";
        prove.hidden = false;
      }
    } catch {
      if (attempt !== generation) return;
      if (sending) {
        register.hidden = true;
        result.textContent = initial
          ? "Penyimpanan belum terkonfirmasi. Minta kode baru dari konsol lokal, lalu buka ulang halaman untuk mengulangi pendaftaran kunci."
          : "Penyimpanan belum terkonfirmasi. Minta persetujuan dan kode baru sebelum mengulang pendaftaran kunci.";
      } else {
        result.textContent = "Pendaftaran belum selesai. Periksa sesi " + sessionName + " dan coba lagi.";
      }
    } finally {
      if (attempt !== generation) return;
      register.disabled = false;
      check.disabled = false;
      if (!prove.hidden) prove.focus();
      else if (register.hidden) check.focus();
    }
  };
  prove.onclick = async () => {
    prove.disabled = true;
    check.disabled = true;
    let sending = false;
    const bearer = getToken();
    const attempt = generation;
    try {
      const options = await (await post(bearer, "/proof/options")).json();
      result.textContent = "Ikuti permintaan verifikasi di browser.";
      const assertion = await navigator.credentials.get({
        publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options),
      });
      if (attempt !== generation) return;
      const response = assertion.toJSON();
      sending = true;
      await post(bearer, "/proof/finish", response);
      if (attempt !== generation) return;
      if (singleKey) {
        prove.hidden = true;
        passwordForm.hidden = false;
        step.textContent = "Buat kata sandi untuk masuk bersama YubiKey ini.";
        result.textContent = "YubiKey berhasil diverifikasi.";
      } else if (primaryProved) {
        prove.hidden = true;
        step.textContent = initial
          ? "Kedua kunci sudah diverifikasi. Akun Admin masih menunggu aktivasi."
          : "Kedua kunci sudah diverifikasi. Akun Admin tetap terkunci.";
        result.textContent = "Verifikasi kunci cadangan berhasil.";
        if (activate) activate.hidden = false;
      } else {
        primaryProved = true;
        step.textContent = "Lepas kunci utama, lalu hubungkan kunci cadangan untuk verifikasi.";
        prove.textContent = "Verifikasi kunci cadangan";
        result.textContent = "Verifikasi kunci utama berhasil.";
      }
    } catch {
      if (attempt !== generation) return;
      if (sending) {
        prove.hidden = true;
        step.hidden = true;
        result.textContent = initial
          ? "Hasil verifikasi belum terkonfirmasi. Minta kode baru dari konsol lokal, lalu buka ulang halaman untuk mengulangi pendaftaran kunci."
          : "Hasil verifikasi belum terkonfirmasi. Minta persetujuan dan kode baru sebelum mengulang pemulihan.";
      } else {
        result.textContent = "Verifikasi belum selesai. Periksa kunci yang terhubung dan sesi " + sessionName + ", lalu coba lagi.";
      }
    } finally {
      if (attempt !== generation) return;
      check.disabled = false;
      prove.disabled = false;
      if (!passwordForm.hidden) password.focus();
      else if (activate && !activate.hidden) activate.focus();
      else if (prove.hidden) check.focus();
      else prove.focus();
    }
  };
  passwordForm.onsubmit = async event => {
    event.preventDefault();
    const button = passwordForm.querySelector("button");
    if (passwordForm.hidden || button.disabled) return;
    const length = Array.from(password.value).length;
    if (length < 15 || length > 128) {
      result.textContent = "Gunakan 15 hingga 128 karakter untuk kata sandi lokal.";
      password.focus();
      return;
    }
    button.disabled = true;
    const bearer = getToken();
    const attempt = generation;
    try {
      const request = fetch(prefix + "/password", {
        method: "POST", headers: {Authorization: "Bearer " + bearer, "Content-Type": "text/plain"},
        credentials: "omit", redirect: "error", cache: "no-store", body: password.value,
      });
      password.value = "";
      const response = await request;
      if (attempt !== generation) return;
      if (response.status !== 204) throw Error();
      forgetToken();
      registration.hidden = true;
      passwordForm.hidden = true;
      check.hidden = true;
      result.textContent = initial || prefix === "/recover-account" ? "Akun Admin sudah aktif." : "Kata sandi tersimpan. Minta operator mengaktifkan akun dan membuka akses lokal.";
    } catch {
      if (attempt === generation) result.textContent = "Penyimpanan kata sandi belum terkonfirmasi. Periksa status akun bersama operator lokal.";
    } finally {
      button.disabled = false;
    }
  };
  return {
    show(profile) {
      if (!["password-key", "dual-key"].includes(profile)) throw Error();
      singleKey = profile === "password-key";
      if (registration.hidden && singleKey) {
        step.textContent = "Hubungkan YubiKey dan sentuh saat diminta browser.";
        register.textContent = "Daftarkan YubiKey";
        prove.textContent = "Verifikasi YubiKey";
      }
      if (registration.hidden) {
        registration.hidden = false;
        register.focus();
      }
    },
    reset() {
      if (activate) activate.hidden = true;
      generation++;
      password.value = "";
      passwordForm.hidden = true;
      singleKey = false;
      saved = 0;
      primaryProved = false;
      registration.hidden = true;
      step.hidden = false;
      step.textContent = "Hubungkan kunci utama. Simpan kunci cadangan untuk langkah berikutnya.";
      register.hidden = false;
      register.disabled = false;
      register.textContent = "Daftarkan kunci utama";
      prove.hidden = true;
      prove.disabled = false;
      prove.textContent = "Verifikasi kunci utama";
    },
  };
}
