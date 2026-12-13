// Price and total of a fill-up, mirroring internal/fuel (plan decision 4):
// given the price, the total is price × amount rounded to the cent; given
// the total, the price is total ÷ amount.

/** Total in cents for volumeMl at centsPerL per litre, rounded half away from zero. */
export function totalFromPrice(centsPerL: number, volumeMl: number): number {
  // Drop floating-point noise first so that an exact half rounds up, like the server.
  const x = Math.round((centsPerL * volumeMl / 1000) * 1e6) / 1e6
  return Math.sign(x) * Math.round(Math.abs(x))
}

/** Price in cents per litre for totalCents paid for volumeMl. */
export function priceFromTotal(totalCents: number, volumeMl: number): number {
  return totalCents * 1000 / volumeMl
}
