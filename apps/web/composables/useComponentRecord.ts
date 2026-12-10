import { ApiError, apiFetch, loginUrl, redirectToLogin } from '~/lib/api'

export function useComponentRecord<T>(
  path: () => string, valid: (data: unknown, previous: T | null) => data is T, reset: () => void
) {
  const session = useNuxtApp().$session
  const router = useRouter()
  const pagePath = useRoute().path
  const mounted = ref(false)
  const active = computed(() => mounted.value && router.currentRoute.value.path === pagePath)
  const record = shallowRef<T | null>(null)
  const pending = ref(false)
  const error = ref('')
  let generation = 0
  let redirecting = false
  let lastVerified: T | null = null

  async function request(opts?: { body: unknown, idempotencyKey?: string, accept: (value: T) => boolean }): Promise<number> {
    if (!active.value || pending.value || !session?.token.value || !session.subjectId.value || redirecting) return 0
    const run = generation
    pending.value = true
    error.value = ''
    try {
      const { data, status } = await apiFetch<unknown>(session, path(), opts
        ? { method: 'POST', body: opts.body, idempotencyKey: opts.idempotencyKey }
        : { method: 'GET' })
      if (run !== generation) return 0
      if (status !== 200 || !valid(data, lastVerified) || (opts && !opts.accept(data))) throw new Error('Invalid item record')
      lastVerified = data
      record.value = data
      return status
    } catch (cause) {
      if (run !== generation) return 0
      const status = cause instanceof ApiError ? cause.status : 502
      if (!opts || status === 401 || status === 403) record.value = null
      if (status === 401) {
        redirecting = true
        redirectToLogin(session, pagePath)
      } else if (cause instanceof ApiError && status < 500) {
        error.value = cause.message
      } else {
        error.value = opts ? 'Hasil penyimpanan belum dapat dipastikan.' : 'Daftar barang belum dapat dimuat.'
      }
      return status
    } finally {
      if (run === generation) pending.value = false
    }
  }

  async function synchronize() {
    const run = ++generation
    lastVerified = null
    record.value = null
    error.value = ''
    pending.value = false
    reset()
    await nextTick()
    if (run !== generation || !active.value || redirecting) return
    if (!session?.token.value || !session.subjectId.value) {
      redirecting = true
      await navigateTo(loginUrl(pagePath), { replace: true })
      return
    }
    await request()
  }

  watch([active, path, () => session?.token.value, () => session?.subjectId.value], synchronize, { flush: 'sync' })
  onMounted(() => { mounted.value = true })
  onBeforeUnmount(() => { mounted.value = false })
  return { record, pending, error, request }
}
