// Keep the bearer in this page's closure. A host cookie would reach other local ports.
(() => {
  const form = document.querySelector("form");
  const input = form.elements.code;
  const check = document.querySelector("#check");
  const result = document.querySelector("#result");
  const registration = document.querySelector("#registration");
  const register = document.querySelector("#register");
  const step = document.querySelector("#key-step");
  let token;
  let saved = 0;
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
        step.hidden = true;
        result.textContent = "Kedua kunci tersimpan. Akses Admin tetap terkunci sampai kedua kunci diverifikasi.";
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
      if (register.hidden) check.focus();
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
