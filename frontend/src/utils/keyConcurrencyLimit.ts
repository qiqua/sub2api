export const MAX_KEY_CONCURRENCY_LIMIT = 2_147_483_647

export function isKeyConcurrencyLimit(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= MAX_KEY_CONCURRENCY_LIMIT
}

export function parseKeyConcurrencyLimit(input: string): number | undefined {
  if (!/^[0-9]+$/.test(input)) return undefined
  const value = Number(input)
  return isKeyConcurrencyLimit(value) ? value : undefined
}
