export default defineNuxtPlugin((app) => {
  if (import.meta.dev || !window.isSecureContext || !('serviceWorker' in navigator)) return
  app.hook('app:mounted', () => {
    navigator.serviceWorker.register('/umnia-sw.js').catch(() => {
      console.warn('Halaman pemberitahuan saat koneksi terputus belum tersedia.')
    })
  })
})
