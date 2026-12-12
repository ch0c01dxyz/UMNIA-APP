(() => {
  const system = window.matchMedia('(prefers-color-scheme: dark)')
  function apply() {
    let saved
    try { saved = localStorage.getItem('umnia-theme') } catch {}
    document.documentElement.dataset.theme = saved === 'light' || saved === 'dark'
      ? saved : system.matches ? 'dark' : 'light'
  }
  apply()
  system.addEventListener('change', apply)
  window.addEventListener('storage', event => {
    if (event.key === 'umnia-theme' || event.key === null) apply()
  })
})()
