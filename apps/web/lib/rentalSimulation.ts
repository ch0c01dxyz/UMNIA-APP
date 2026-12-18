export type RentalScenario = 'exchange' | 'return'

export interface TrialInputs {
  paid: string
  original: string
  replacement: string
  items: string
  lateDays: string
  dailyFee: string
  damage: string
}

export const sampleInputs: TrialInputs = {
  paid: '20.000', original: '20.000', replacement: '15.000',
  items: '2', lateDays: '1', dailyFee: '10.000', damage: '0'
}

function readMoney(value: string): number | null {
  if (!/^(?:[0-9]{1,10}|[0-9]{1,3}(?:\.[0-9]{3}){1,3})$/.test(value)) return null
  const amount = Number(value.replaceAll('.', ''))
  return amount <= 9999999999 ? amount : null
}

export function calculateTrial(scenario: RentalScenario, inputs: TrialInputs) {
  if (scenario === 'exchange') {
    const original = readMoney(inputs.original)
    const replacement = readMoney(inputs.replacement)
    if (original === null || replacement === null) return null
    const paid = readMoney(inputs.paid)
    if (paid === null || paid > original) return null
    const difference = replacement - original
    return { charge: Math.max(0, difference), reduction: Math.min(original - paid, Math.max(0, -difference)), credit: Math.max(0, paid - replacement), late: 0, damage: 0 }
  }
  const dailyFee = readMoney(inputs.dailyFee)
  const damage = readMoney(inputs.damage)
  if (!/^[1-9][0-9]{0,2}$/.test(inputs.items) || !/^(0|[1-9][0-9]{0,2})$/.test(inputs.lateDays) ||
      dailyFee === null || damage === null) return null
  const late = Number(inputs.items) * Number(inputs.lateDays) * dailyFee
  if (!Number.isSafeInteger(late + damage)) return null
  return { charge: late + damage, credit: 0, late, damage }
}
