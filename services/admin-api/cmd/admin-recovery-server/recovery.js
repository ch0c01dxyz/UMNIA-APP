import {bindKeys} from "./key-ceremony.js";
// Keep the bearer in this page's closure. A host cookie would reach other local ports.
function startRecovery(redeemHeaders = {}, redeemCredentials = "omit", onRedeemError, prefix = "") {
  const form = document.querySelector("form");
  const input = form.elements.code;
  const check = document.querySelector("#check");
  const result = document.querySelector("#result");
  let token;
  const keys = bindKeys(() => token, false, () => { token = undefined; }, prefix);
  async function verify() {
    const response = await fetch(prefix + "/session", {headers: {Authorization: "Bearer " + token}, credentials: "omit", redirect: "error"});
    if (!response.ok) throw Error();
    const profile = response.headers.get("X-UMNIA-Admin-Profile");
    if (prefix && profile !== "password-key") throw Error();
    keys.show(profile);
    result.textContent = prefix ? "Hubungkan YubiKey pengganti untuk akun ini." : "Sesi pemulihan aktif. Akses Admin tetap terkunci.";
  }
  function denied() { result.textContent = "Sesi pemulihan tidak dapat dikonfirmasi."; }
  check.onclick = () => verify().catch(denied);
  form.onsubmit = async event => {
    event.preventDefault();
    const code = input.value;
    input.value = "";
    form.querySelector("button").disabled = true;
    try {
      const response = await fetch(prefix + "/redeem", {method: "POST", headers: {"Content-Type": "application/x-www-form-urlencoded", ...redeemHeaders}, body: new URLSearchParams({code}), credentials: redeemCredentials, redirect: "error"});
      if (!response.ok) throw Error();
      token = await response.text();
      await verify();
      form.hidden = true;
      check.hidden = false;
    } catch {
      denied();
      onRedeemError?.();
    }
    finally { form.querySelector("button").disabled = false; }
  };
}
