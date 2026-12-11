import {bindKeys} from "/key-ceremony.js";
(() => {
  const form = document.querySelector("#redeem");
  const input = form.elements.code;
  const submit = form.querySelector("button");
  const check = document.querySelector("#check");
  const activate = document.querySelector("#activate");
  const result = document.querySelector("#result");
  let token;
  let pageGeneration = 0;
  const keys = bindKeys(() => token, true, () => { token = undefined; });

  async function checkSession(accepted) {
    const bearer = token;
    check.disabled = true;
    activate.disabled = true;
    try {
      const response = await fetch("/session", {
        headers: {Authorization: "Bearer " + bearer},
        credentials: "omit", redirect: "error", cache: "no-store",
      });
      if (token !== bearer) return;
      if (response.status === 403) {
        token = undefined;
        keys.reset();
        form.hidden = false;
        check.hidden = true;
        result.textContent = "Sesi pendaftaran berakhir. Minta kode baru dari konsol lokal.";
        input.focus();
        return;
      }
      if (response.status !== 204) throw Error();
      keys.show(response.headers.get("X-UMNIA-Admin-Profile"));
      result.textContent = accepted
        ? "Kode diterima. Pendaftaran Admin masih menunggu penyelesaian."
        : "Sesi pendaftaran aktif. Pendaftaran Admin masih menunggu penyelesaian.";
    } catch {
      result.textContent = "Sesi pendaftaran belum terkonfirmasi. Periksa kembali sesi di tab ini.";
    } finally {
      check.disabled = false;
      activate.disabled = false;
    }
  }

  form.onsubmit = async (event) => {
    event.preventDefault();
    if (submit.disabled) return;
    submit.disabled = true;
    const attempt = pageGeneration;
    const body = new URLSearchParams({code: input.value});
    input.value = "";
    try {
      const response = await fetch("/redeem", {
        method: "POST", headers: {"Content-Type": "application/x-www-form-urlencoded"},
        body, credentials: "omit", redirect: "error", cache: "no-store",
      });
      if (response.status === 429) {
        result.textContent = "Tunggu sebentar, lalu masukkan kembali kode pendaftaran.";
        return;
      }
      if (!response.ok) throw Error();
      const bearer = await response.text();
      if (!/^[A-Za-z0-9_-]{43}$/.test(bearer)) throw Error();
      if (pageGeneration !== attempt) return;
      token = bearer;
      form.hidden = true;
      check.hidden = false;
      await checkSession(true);
      if (!check.hidden && document.querySelector("#registration").hidden) check.focus();
    } catch {
      result.textContent = "Kode belum terkonfirmasi. Hubungi penerbit kode di konsol lokal.";
    } finally {
      submit.disabled = false;
    }
  };
  activate.onclick = async () => {
    if (!token || activate.disabled || activate.hidden) return;
    const bearer = token;
    activate.disabled = true;
    // After a lost response, /session may already be closed. Keep its bearer
    // for a retry against the activation receipt until this tab closes.
    check.hidden = true;
    try {
      const response = await fetch("/enrollment/activate", {
        method: "POST", headers: {Authorization: "Bearer " + bearer},
        credentials: "omit", redirect: "error", cache: "no-store",
      });
      if (token !== bearer) return;
      if (response.status === 403) {
        token = undefined;
        keys.reset();
        form.hidden = false;
        result.textContent = "Aktivasi ditolak. Hubungi operator lokal untuk memeriksa status akun.";
        input.focus();
        return;
      }
      if (response.status !== 204) throw Error();
      token = undefined;
      input.value = "";
      keys.reset();
      result.textContent = "Akun Admin sudah aktif.";
      result.focus();
    } catch {
      if (token === bearer) {
        result.textContent = "Aktivasi belum terkonfirmasi. Pilih Aktifkan akun Admin lagi di tab ini.";
      }
    } finally {
      activate.disabled = false;
    }
  };
  check.onclick = () => checkSession(false);
  window.addEventListener("pagehide", () => {
    pageGeneration++;
    token = undefined;
    keys.reset();
    input.value = "";
    form.hidden = false;
    check.hidden = true;
    result.textContent = "";
  });
})();
