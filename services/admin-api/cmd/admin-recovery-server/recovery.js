// Keep the bearer in this page's closure. A host cookie would reach other local ports.
(() => {
  const form = document.querySelector("form");
  const input = form.elements.code;
  const check = document.querySelector("#check");
  const result = document.querySelector("#result");
  const registration = document.querySelector("#registration");
  const register = document.querySelector("#register");
  const prove = document.querySelector("#prove");
  const step = document.querySelector("#key-step");
  let token;
  let saved = 0;
  let primaryProved = false;
  async function post(path, credential) {
    const headers = {Authorization: "Bearer " + token};
    if (credential) headers["Content-Type"] = "application/json";
    const response = await fetch(path, {method: "POST", headers, credentials: "omit",
      redirect: "error", body: credential && JSON.stringify(credential)});
    if (!response.ok) throw Error();
    return response;
  }
  register.onclick = async () => {
    register.disabled = true;
    check.disabled = true;
    let sending = false;
    try {
      result.textContent = "Ikuti petunjuk kunci keamanan di browser.";
      const options = await (await post("/registration/options")).json();
      const key = await navigator.credentials.create({
        publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options),
      });
      const response = key.toJSON();
      sending = true;
      await post("/registration/finish", response);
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
      if (sending) {
        register.hidden = true;
        result.textContent = "Penyimpanan belum terkonfirmasi. Minta persetujuan dan kode baru sebelum mengulang pendaftaran kedua kunci.";
      } else {
        result.textContent = "Pendaftaran belum selesai. Periksa sesi pemulihan dan coba lagi.";
      }
    } finally {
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
    try {
      const options = await (await post("/proof/options")).json();
      result.textContent = "Ikuti permintaan verifikasi di browser.";
      const assertion = await navigator.credentials.get({
        publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options),
      });
      const response = assertion.toJSON();
      sending = true;
      await post("/proof/finish", response);
      if (primaryProved) {
        prove.hidden = true;
        step.textContent = "Kedua kunci sudah diverifikasi. Akun Admin tetap terkunci.";
        result.textContent = "Verifikasi kunci cadangan berhasil.";
      } else {
        primaryProved = true;
        step.textContent = "Lepas kunci utama, lalu hubungkan kunci cadangan untuk verifikasi.";
        prove.textContent = "Verifikasi kunci cadangan";
        result.textContent = "Verifikasi kunci utama berhasil.";
      }
    } catch {
      if (sending) {
        prove.hidden = true;
        step.hidden = true;
        result.textContent = "Hasil verifikasi belum terkonfirmasi. Minta persetujuan dan kode baru sebelum mengulang pemulihan.";
      } else {
        result.textContent = "Verifikasi belum selesai. Periksa kunci yang terhubung dan sesi pemulihan, lalu coba lagi.";
      }
    } finally {
      check.disabled = false;
      prove.disabled = false;
      if (prove.hidden) check.focus();
      else prove.focus();
    }
  };
  async function verify() {
    const response = await fetch("/session", {headers: {Authorization: "Bearer " + token}, credentials: "omit", redirect: "error"});
    if (!response.ok) throw Error();
    result.textContent = "Sesi pemulihan aktif. Akses Admin tetap terkunci.";
  }
  function denied() { result.textContent = "Sesi pemulihan tidak dapat dikonfirmasi."; }
  check.onclick = () => verify().catch(denied);
  form.onsubmit = async event => {
    event.preventDefault();
    const code = input.value;
    input.value = "";
    form.querySelector("button").disabled = true;
    try {
      const response = await fetch("/redeem", {method: "POST", headers: {"Content-Type": "application/x-www-form-urlencoded"}, body: new URLSearchParams({code}), credentials: "omit", redirect: "error"});
      if (!response.ok) throw Error();
      token = await response.text();
      await verify();
      form.hidden = true;
      check.hidden = false;
      registration.hidden = false;
      register.focus();
    } catch { denied(); }
    finally { form.querySelector("button").disabled = false; }
  };
})();
