export interface Item {
  code: string
  name: string
  asset_cost_idr: number
}
export interface Roster {
  workspace_id: string
  asset_id: string
  revision: number
  items: Item[]
}
export type Outcome = 'returned' | 'damaged' | 'lost'
export interface CustodyItem extends Item {
  outcome: Outcome | null
  received_at: string | null
  resolved_at: string | null
  effective_date: string | null
}
export interface Receipts {
  workspace_id: string
  draft_id: string
  courier_date_basis: 'received' | 'dispatched'
  items: CustodyItem[]
}

export const outcomes: Record<Outcome, string> = { returned: 'Utuh', damaged: 'Rusak', lost: 'Hilang' }
export const codePattern = /^[a-zA-Z0-9._-]{1,64}$/

function validItems(items: unknown): items is Item[] {
  return Array.isArray(items) && items.length <= 100 && items.every(item => item &&
    typeof item.code === 'string' && codePattern.test(item.code) &&
    typeof item.name === 'string' && item.name.trim().length > 0 && [...item.name].length <= 120 &&
    Number.isSafeInteger(item.asset_cost_idr) && item.asset_cost_idr >= 0) &&
    new Set(items.map(item => item.code)).size === items.length
}

export function validRoster(input: unknown, ws: string, asset: string): input is Roster {
  const row = input as Roster | null
  return !!row && row.workspace_id === ws && row.asset_id === asset &&
    Number.isSafeInteger(row.revision) && row.revision >= 0 && validItems(row.items)
}

function validInstant(value: unknown): boolean {
  return typeof value === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z$/.test(value) &&
    Number.isFinite(Date.parse(value))
}

export function validReceipts(input: unknown, ws: string, draft: string): input is Receipts {
  const row = input as Receipts | null
  return !!row && row.workspace_id === ws && row.draft_id === draft &&
    (row.courier_date_basis === 'received' || row.courier_date_basis === 'dispatched') &&
    validItems(row.items) && row.items.every(item => {
      if (item.outcome === null) return item.resolved_at === null && item.received_at === null && item.effective_date === null
      if (!validInstant(item.resolved_at)) return false
      if (item.outcome === 'lost') return item.received_at === null && item.effective_date === null
      return (item.outcome === 'returned' || item.outcome === 'damaged') &&
        validInstant(item.received_at) && typeof item.effective_date === 'string' &&
        /^\d{4}-\d{2}-\d{2}$/.test(item.effective_date)
    })
}

export function sameRoster(a: Item[], b: Item[]): boolean {
  const items = new Map(b.map(item => [item.code, item]))
  return a.length === b.length && a.every(item => {
    const other = items.get(item.code)
    return other?.name === item.name && other.asset_cost_idr === item.asset_cost_idr
  })
}

export function continuesReceipts(previous: Receipts, next: Receipts): boolean {
  if (previous.courier_date_basis !== next.courier_date_basis || !sameRoster(previous.items, next.items)) return false
  const latest = new Map(next.items.map(item => [item.code, item]))
  return previous.items.every(item => {
    if (item.outcome === null) return true
    const saved = latest.get(item.code)!
    return saved.outcome === item.outcome && saved.received_at === item.received_at &&
      saved.resolved_at === item.resolved_at && saved.effective_date === item.effective_date
  })
}
