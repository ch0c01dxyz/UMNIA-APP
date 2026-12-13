(() => {
  const root = document.documentElement
  let dark = window.matchMedia('(prefers-color-scheme: dark)').matches
  try {
    const saved = localStorage.getItem('admin-theme')
    if (saved === 'dark' || saved === 'light') dark = saved === 'dark'
  } catch {}
  root.dataset.theme = dark ? 'dark' : 'light'
  document.addEventListener('DOMContentLoaded', () => {
    const toggle = document.getElementById('theme')
    function render() {
      toggle.setAttribute('aria-pressed', String(dark))
      toggle.textContent = dark ? 'Mode terang' : 'Mode gelap'
    }
    render()
    toggle.addEventListener('click', () => {
      dark = !dark
      root.dataset.theme = dark ? 'dark' : 'light'
      render()
      try { localStorage.setItem('admin-theme', root.dataset.theme) } catch {}
    })
  })
})()
