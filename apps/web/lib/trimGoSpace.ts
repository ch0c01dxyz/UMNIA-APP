// strings.TrimSpace Go: JS trim berbeda — Go memangkas U+0085 tapi TIDAK
// memangkas U+FEFF; JS sebaliknya. Samakan dengan Go sebelum validasi
// panjang (rune) dan pengiriman, supaya server menerima yang klien
// nyatakan valid dan identitas nilai/SKU tidak berubah diam-diam.
const GO_TRIM_RE = /^[\t\n\v\f\r \u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]+|[\t\n\v\f\r \u0085\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]+$/g
export const trimGoSpace = (s: string) => s.replace(GO_TRIM_RE, '')
