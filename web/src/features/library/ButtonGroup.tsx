interface ButtonGroupProps<T extends string> {
  label: string
  value: T
  onChange: (value: T) => void
  options: readonly { value: T; label: string }[]
}

/** A row of buttons of which one is pressed, wrapping on phones. */
export function ButtonGroup<T extends string>({ label, value, onChange, options }: ButtonGroupProps<T>) {
  return (
    <div className="flex flex-wrap rounded-md border border-zinc-800 bg-zinc-900 p-0.5 sm:inline-flex" role="group" aria-label={label}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={value === o.value}
          onClick={() => { onChange(o.value) }}
          className={`focus-ring rounded px-3 py-1.5 text-sm ${value === o.value ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-400 hover:text-zinc-200'}`}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}
