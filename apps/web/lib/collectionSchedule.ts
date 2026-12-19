export function collectionDate(value: string) {
  return new Date(value + 'T00:00:00+07:00').toLocaleDateString('id-ID', {
    timeZone: 'Asia/Jakarta', day: 'numeric', month: 'long', year: 'numeric'
  })
}

export function scheduleLabel(day: string, today: string, promise = false) {
  const label = promise ? 'Janji bayar' : 'Tindak lanjut'
  if (day === today) return label + ' hari ini'
  return label + (day < today ? ' terlewat · ' : ' · ') + collectionDate(day)
}
