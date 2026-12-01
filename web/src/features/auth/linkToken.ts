import { useState } from 'react'

/**
 * The token is in the link's fragment, so it never reaches server logs. It is
 * read once and removed from the address bar.
 */
export function useLinkToken(): string {
  const [token] = useState(() => {
    const raw = window.location.hash.slice(1)
    if (raw) window.history.replaceState(null, '', window.location.pathname + window.location.search)
    return raw
  })
  return token
}
