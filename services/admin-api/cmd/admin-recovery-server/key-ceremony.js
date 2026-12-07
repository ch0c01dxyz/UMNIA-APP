export function bindKeys(getToken, initial) {
  const check = document.querySelector("#check");
  const result = document.querySelector("#result");
  const registration = document.querySelector("#registration");
  const register = document.querySelector("#register");
  const prove = document.querySelector("#prove");
  const activate = initial ? document.querySelector("#activate") : null;
  const step = document.querySelector("#key-step");
  let saved = 0;
  let primaryProved = false;
  let generation = 0;
  const sessionName = initial ? "pendaftaran" : "pemulihan";
  async function post(bearer, path, credential) {
    const headers = {Authorization: "Bearer " + bearer};
    if (credential) headers["Content-Type"] = "application/json";
    const response = await fetch((initial ? "/enrollment" : "") + path, {method: "POST", headers, credentials: "omit",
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
      if (saved === 1) {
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
          ? "Penyimpanan belum terkonfirmasi. Minta kode baru dari konsol lokal, lalu buka ulang halaman untuk mendaftarkan kedua kunci dari awal."
          : "Penyimpanan belum terkonfirmasi. Minta persetujuan dan kode baru sebelum mengulang pendaftaran kedua kunci.";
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
      if (primaryProved) {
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
          ? "Hasil verifikasi belum terkonfirmasi. Minta kode baru dari konsol lokal, lalu buka ulang halaman untuk mendaftarkan kedua kunci dari awal."
          : "Hasil verifikasi belum terkonfirmasi. Minta persetujuan dan kode baru sebelum mengulang pemulihan.";
      } else {
        result.textContent = "Verifikasi belum selesai. Periksa kunci yang terhubung dan sesi " + sessionName + ", lalu coba lagi.";
      }
    } finally {
      if (attempt !== generation) return;
      check.disabled = false;
      prove.disabled = false;
      if (activate && !activate.hidden) activate.focus();
      else if (prove.hidden) check.focus();
      else prove.focus();
    }
  };
  return {
    show() {
      if (registration.hidden) {
        registration.hidden = false;
        register.focus();
      }
    },
    reset() {
      if (activate) activate.hidden = true;
      generation++;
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
