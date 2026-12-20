// Network-only navigations. Never store application pages or handle API calls,
// requests that change state, or subresource requests.
self.addEventListener('fetch', event => {
  const request = event.request
  if (request.method !== 'GET' || request.mode !== 'navigate' || request.destination !== 'document') return
  const url = new URL(request.url)
  if (url.origin !== self.location.origin || /^\/api(?:\/|$)/i.test(url.pathname)) return

  event.respondWith(fetch(request).catch(() => new Response(offline, {
    status: 503,
    headers: {
      'Content-Type': 'text/html; charset=utf-8',
      'Cache-Control': 'no-store',
      'Content-Security-Policy': "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'",
      'Referrer-Policy': 'no-referrer'
    }
  })))
})

// Kept in the worker so a failed connection never needs a second request.
const offline = `<!doctype html>
<html lang="id">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Koneksi terputus — UMNIA</title>
<style>
  * { box-sizing: border-box }
  body { margin: 0; padding: 1rem; min-height: 100vh; min-height: 100svh; display: grid; place-items: center; font: 1rem/1.6 system-ui,sans-serif;
    color: #020618; background: #f8fafc; --surface: #fff; --line: #e2e8f0; --muted: #45556c; --action: #9f2d00; --on-action: white }
  @media (prefers-color-scheme: dark) {
    body { color: #f8fafc; background: #020618; --surface: #0f172b; --line: #314158; --muted: #cad5e2; --action: #ff8904; --on-action: #020618 }
  }
  main { width: min(100%, 30rem); padding: clamp(1rem, 5vw, 2rem); background: var(--surface); border: 1px solid var(--line);
    border-radius: 1.25rem; box-shadow: 0 .75rem 3rem #0206180d }
  b { display: flex; align-items: center; gap: .6rem; letter-spacing: .08em }
  span { display: grid; place-items: center; width: 2rem; height: 2rem; background: #ff8904; color: #020618; border-radius: .65rem .15rem .65rem .65rem }
  h1 { font-size: clamp(1.4rem, 5vw, 1.85rem); margin: 1.5rem 0 .5rem; line-height: 1.25 }
  p { color: var(--muted); margin: .5rem 0 1rem }
  a { display: block; background: var(--action); color: var(--on-action); font-weight: 650; padding: .8rem; text-align: center;
    text-decoration: none; border-radius: .8rem; margin-top: 1.5rem }
  a:focus-visible { outline: 3px solid currentColor; outline-offset: -6px }
</style>
</head>
<body>
<main>
  <b><span aria-hidden="true">U</span>UMNIA</b>
  <h1>Koneksi terputus</h1>
  <p>Periksa koneksi internet Anda, lalu buka kembali halaman masuk.</p>
  <p>Baru mencatat pembayaran? Periksa riwayat pembayaran setelah masuk agar transaksi tidak tercatat dua kali.</p>
  <a href="/login">Buka halaman masuk</a>
</main>
</body>
</html>`
