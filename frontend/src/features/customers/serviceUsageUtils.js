// Money in this feature is counted in satang (integers) so 100 ÷ 3 never drifts like floats do.

const MONEY_PATTERN = /^\d+(\.\d{1,2})?$/

// "125.5" → 12550 · null when not a non-negative amount with at most 2 decimals
export function toSatang(value) {
  const text = String(value ?? '').trim()
  if (!MONEY_PATTERN.test(text)) return null
  const [baht, fraction = ''] = text.split('.')
  return Number(baht) * 100 + Number(fraction.padEnd(2, '0'))
}

// API decimals may come as "100" or "100.00"; anything unexpected counts as 0
export const apiSatang = (value) => toSatang(value) ?? 0

// 12550 → "125.50" (the string the backend expects)
export const fromSatang = (satang) => `${Math.floor(satang / 100)}.${String(satang % 100).padStart(2, '0')}`

// Same as computeCommissions in backend/internal/service-usage/record.go
// each: everyone gets C · split: C/n rounded down to satang, the remainder goes to the first person
export function previewCommissions(mode, count, serviceCommSatang) {
  if (count === 0) return []
  if (mode === 'each') return Array(count).fill(serviceCommSatang)
  const share = Math.floor(serviceCommSatang / count)
  const shares = Array(count).fill(share)
  shares[0] = serviceCommSatang - share * (count - 1)
  return shares
}

export const MAX_STAFF = 5
