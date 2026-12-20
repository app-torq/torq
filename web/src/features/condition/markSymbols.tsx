import type { DamageMarkKind } from '../../lib/types'
import type { Tone } from '../../components/ui'

/** The kinds in the order the map offers them. */
export const markKinds: DamageMarkKind[] = ['damage', 'rust', 'leak']

/** Badge tone of each kind, matching the colour of its symbol. */
export const kindTone: Record<DamageMarkKind, Tone> = { damage: 'red', rust: 'amber', leak: 'sky' }

/**
 * The symbol of a kind: a red diamond with a cross for damage, an orange dot
 * for rust, a blue droplet for leaks. Colour and shape differ, so the kinds
 * stay apart for colour-blind users too. A dark outline keeps them visible on
 * the line art.
 */
export function MarkSymbol({ kind, size = 18 }: { kind: DamageMarkKind; size?: number }) {
  return (
    <svg viewBox="0 0 20 20" width={size} height={size} aria-hidden="true" className="shrink-0" data-kind={kind}>
      {kind === 'damage' && (
        <>
          <path d="M10 1.5 18.5 10 10 18.5 1.5 10Z" className="fill-red-500 stroke-zinc-950" strokeWidth={1.5} strokeLinejoin="round" />
          <path d="M7 7l6 6M13 7l-6 6" className="stroke-white" strokeWidth={2} strokeLinecap="round" />
        </>
      )}
      {kind === 'rust' && <circle cx={10} cy={10} r={7.5} className="fill-orange-500 stroke-zinc-950" strokeWidth={1.5} />}
      {kind === 'leak' && (
        <path
          d="M10 1.5C10 1.5 3.75 9 3.75 12.75a6.25 6.25 0 0 0 12.5 0C16.25 9 10 1.5 10 1.5Z"
          className="fill-sky-400 stroke-zinc-950"
          strokeWidth={1.5}
          strokeLinejoin="round"
        />
      )}
    </svg>
  )
}
