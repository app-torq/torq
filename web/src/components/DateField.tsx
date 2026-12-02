import { useRef, useState, type InputHTMLAttributes, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CalendarDays } from 'lucide-react'
import { useSession } from '../app/session'
import type { DateFormat } from '../lib/types'
import { useFormat } from '../lib/useFormat'
import { Field, fieldInputClass } from './Field'

// Dates are typed in the user's date format, not the browser's (#84): the
// browser's own date input follows the browser language and ignores it.

const placeholderKey: Record<DateFormat, string> = { 'DD.MM.YYYY': 'dmy', 'MM/DD/YYYY': 'mdy', 'YYYY-MM-DD': 'ymd' }

function iso(y: number, m: number, d: number): string | null {
  const date = new Date(Date.UTC(y, m - 1, d))
  if (y < 1000 || date.getUTCFullYear() !== y || date.getUTCMonth() !== m - 1 || date.getUTCDate() !== d) return null
  return `${String(y)}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}`
}

/**
 * The ISO date (YYYY-MM-DD) for typed text in the user's date format, or null
 * when it isn't a date. ISO is always accepted; day and month may have one digit.
 */
export function parseDateInput(text: string, format: DateFormat): string | null {
  const t = text.trim()
  const ymd = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(t)
  if (ymd) return iso(Number(ymd[1]), Number(ymd[2]), Number(ymd[3]))
  if (format === 'YYYY-MM-DD') return null
  const parts = /^(\d{1,2})[./-](\d{1,2})[./-](\d{4})$/.exec(t)
  if (!parts) return null
  const [a, b, y] = [Number(parts[1]), Number(parts[2]), Number(parts[3])]
  return format === 'DD.MM.YYYY' ? iso(y, b, a) : iso(y, a, b)
}

/** A filter takes a date only once it is complete, or '' to clear it. */
export function isFilterDate(value: string): boolean {
  return value === '' || /^\d{4}-\d{2}-\d{2}$/.test(value)
}

type DateInputProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange' | 'value' | 'type'> & {
  /** ISO date, '' for none; text that isn't a date is passed through so the server can refuse it. */
  value: string
  onChange: (value: string) => void
  highlighted?: boolean
}

/** A text input in the user's date format with a button that opens the browser's calendar. */
export function DateInput({ value, onChange, highlighted, className = '', onBlur, ...rest }: DateInputProps) {
  const { t } = useTranslation('common')
  const { user } = useSession()
  const fmt = useFormat()
  const picker = useRef<HTMLInputElement>(null)
  // What the user is typing; null shows the value in their format.
  const [draft, setDraft] = useState<string | null>(null)
  const validIso = /^\d{4}-\d{2}-\d{2}$/.test(value)
  const shown = draft ?? (validIso ? fmt.date(value) : value)
  const openPicker = () => {
    const el = picker.current
    if (!el) return
    try {
      el.showPicker()
    } catch {
      el.focus()
    }
  }
  return (
    <div className={`relative ${className}`}>
      <input
        {...rest}
        type="text"
        autoComplete="off"
        placeholder={t(`dateInput.${placeholderKey[user.date_format]}`)}
        value={shown}
        onChange={(e) => {
          setDraft(e.target.value)
          onChange(e.target.value.trim() === '' ? '' : (parseDateInput(e.target.value, user.date_format) ?? e.target.value))
        }}
        onBlur={(e) => {
          if (parseDateInput(e.target.value, user.date_format) !== null || e.target.value.trim() === '') setDraft(null)
          onBlur?.(e)
        }}
        className={`${fieldInputClass(highlighted)} pr-10 tabular-nums`}
      />
      <button
        type="button"
        onClick={openPicker}
        disabled={rest.disabled}
        aria-label={t('dateInput.pick')}
        title={t('dateInput.pick')}
        className="focus-ring absolute inset-y-1 right-1 inline-flex w-8 items-center justify-center rounded text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
      >
        <CalendarDays size={16} />
      </button>
      {/* The browser's calendar only; typing happens in the field above. */}
      <input
        ref={picker}
        type="date"
        tabIndex={-1}
        aria-hidden
        className="pointer-events-none absolute bottom-0 right-0 h-px w-px opacity-0"
        value={validIso ? value : ''}
        onChange={(e) => {
          setDraft(null)
          onChange(e.target.value)
        }}
      />
    </div>
  )
}

type DateFieldProps = Omit<DateInputProps, 'id'> & {
  label: ReactNode
  error?: string | undefined
  hint?: ReactNode
  optional?: boolean
}

/** A labelled date field in a form (see DateInput). */
export function DateField({ label, error, hint, optional, className, ...rest }: DateFieldProps) {
  return (
    <Field label={label} error={error} hint={hint} optional={optional ?? false} className={className ?? ''}>
      {(a) => <DateInput {...a} {...rest} />}
    </Field>
  )
}
