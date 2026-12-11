// Keep the tab secret in memory until this page closes.
const bytes = crypto.getRandomValues(new Uint8Array(32));
const tab = btoa(String.fromCharCode(...bytes)).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
const headers = {"X-Umnia-Recovery-Tab": tab};
const form = document.querySelector("#redeem");
const code = form.elements.code;
const submit = form.querySelector("button");
const message = document.querySelector("#result");
const retry = document.createElement("button");
retry.type = "button";
retry.textContent = "Coba siapkan permintaan lagi";
retry.hidden = true;
form.append(retry);
code.disabled = true;
submit.disabled = true;
code.inputMode = "numeric";
code.maxLength = 9;
code.pattern = "[0-9]{4} ?[0-9]{4}";
code.title = "Delapan angka, dengan spasi opsional setelah angka keempat.";
// Install the submit handler before the PIN fields are enabled.
startRecovery(headers, "same-origin", () => {
  message.textContent = "Penukaran gagal. Periksa delapan angka. Jika kode kedaluwarsa atau sudah lima kali salah, minta persetujuan baru dan siapkan permintaan lagi.";
  retry.hidden = false;
});

async function prepareRequest() {
  retry.hidden = true;
  code.disabled = true;
  submit.disabled = true;
  message.textContent = "Menyiapkan permintaan pemulihan…";
  try {
    const response = await fetch("/vm-pin-request", {
      method: "POST", credentials: "same-origin", headers, redirect: "error"
    });
    if (!response.ok) throw Error();
    message.textContent = "Permintaan siap. Terbitkan kode di konsol VM, lalu ketik 8 angka di sini.";
    code.disabled = false;
    submit.disabled = false;
    code.focus();
  } catch {
    message.textContent = "Permintaan belum siap. Periksa persetujuan pemulihan lalu coba lagi.";
    retry.hidden = false;
  }
}
retry.onclick = prepareRequest;
prepareRequest();
