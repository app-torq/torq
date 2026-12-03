import type { useFormat } from './useFormat'

/** File size for display: KB below one megabyte, MB with one decimal above. */
export function sizeLabel(bytes: number, fmt: ReturnType<typeof useFormat>): string {
  if (bytes >= 1024 * 1024) return `${fmt.number(bytes / (1024 * 1024), { maxDecimals: 1 })} MB`
  return `${fmt.number(Math.max(1, Math.round(bytes / 1024)))} KB`
}
