import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, Download, Mail, Printer } from 'lucide-react'
import { API_BASE, api, withQuery } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useFormat } from '../../lib/useFormat'
import { powerW } from '../../lib/format'
import { useErrorText } from '../../lib/errors'
import { knownVehicleType, type EmailResult, type VehicleHistory } from '../../lib/types'
import { Button } from '../../components/Button'
import { Checkbox } from '../../components/Field'
import { ErrorBanner, Loading, Notice } from '../../components/ui'
import { BRAND } from '../../lib/brand'
import { useSession } from '../../app/session'
import { entryReading } from '../vehicles/readings'
import { itemLabel } from '../service-log/hooks'
import { useVehicle } from '../vehicles/hooks'
import { motorcycleSpecLines, partsSpecLines, suspensionSpecLines } from '../vehicles/specLines'
import { spareWheelDetails, spareWheelTitle, tyreSetDetails, tyreSetTitle, tyreSwapSetsLine, tyreTreadLine } from './tyreLines'
import { useCan } from '../../lib/permissions'
import { RichText } from '../../components/RichText'

/**
 * Printable Vehicle History Report (FR-047). Rendered outside the app layout.
 * On screen it is dark like every page; print: variants switch to black on
 * white for paper only (research R15).
 */
export function HistoryPrintPage() {
  const { id } = useParams()
  const vehicleId = Number(id)
  const { t } = useTranslation(['reports', 'vehicles', 'specs', 'service', 'repairs', 'accessories', 'tyres', 'reminders'])
  const fmt = useFormat()
  const errorText = useErrorText()
  const [costs, setCosts] = useState(true)
  const [notes, setNotes] = useState(true)
  const [photo, setPhoto] = useState(true)
  const vehicle = useVehicle(vehicleId)
  const photoUrl = vehicle.data?.avatar_url ?? null
  const showPhoto = photo && photoUrl !== null
  const seesCosts = useCan('costs.view')
  const seesNotes = useCan('notes.view')
  const seesIds = useCan('vehicle_ids.view')
  const seesServices = useCan('service_logs.view')
  const seesRepairs = useCan('repairs.view')
  const params = { include_costs: costs, include_notes: notes }
  const history = useQuery({
    queryKey: queryKeys.history(vehicleId, params),
    queryFn: () => api.get<VehicleHistory>(`/vehicles/${vehicleId}/history`, { ...params, format: 'json', download: '0' }),
  })
  // The photo only goes into the PDF, so it isn't part of the preview's query.
  const exportUrl = (format: 'json' | 'csv' | 'pdf') =>
    API_BASE + withQuery(`/vehicles/${vehicleId}/history`, format === 'pdf' ? { ...params, include_photo: showPhoto, format } : { ...params, format })
  const h = history.data
  const none = t('common:state.none')
  const { instance, user } = useSession()
  const { branding } = instance
  // The PDF goes only to the reader's own confirmed address (#62).
  const canMail = instance.email_available && !instance.demo_mode
  const mailPdf = useMutation({
    mutationFn: () => api.post<{ result: EmailResult }>(`/vehicles/${vehicleId}/history/email`, { ...params, include_photo: showPhoto }).then((r) => r.result),
  })
  const contact = branding.contact
  const contactLines = contact ? [contact.address, contact.phone, contact.email, contact.website].filter(Boolean) : []
  const motorcycle = h?.vehicle.vehicle_type === 'motorcycle'
  // One label/value row per spec, in the order the PDF lists them (#132).
  const specRows: [string, string][] = h ? [
    ...(h.specs.engine_oil_viscosity || h.specs.engine_oil_spec
      ? [[t('specs:groups.engineOil'), [h.specs.engine_oil_viscosity, h.specs.engine_oil_spec, typeof h.specs.engine_oil_capacity_ml === 'number' ? fmt.volume(h.specs.engine_oil_capacity_ml) : null].filter(Boolean).join(' · ')] as [string, string]]
      : []),
    ...(!motorcycle && typeof h.specs.wheel_lug_torque_nm === 'number' ? [[t('specs:fields.lugTorque'), fmt.torque(h.specs.wheel_lug_torque_nm)] as [string, string]] : []),
    ...partsSpecLines(h.specs, h.vehicle.fuel_type, fmt, t).map(splitSpecLine),
    ...(motorcycle ? [...motorcycleSpecLines(h.specs, fmt, t), ...suspensionSpecLines(h.specs, fmt, t)].map(splitSpecLine) : []),
    ...h.spec_entries.map((e): [string, string] => [e.label, e.value]),
  ] : []
  const spareDetails = h?.spare_wheel ? spareWheelDetails(h.spare_wheel, h.vehicle.odometer_unit, fmt, t) : ''
  const planHasNotes = (h?.service_plan ?? []).some((it) => it.note)
  // The short interval of the PDF: "10,000 km / 12 months"; intervals in days aren't shown.
  const planInterval = (it: NonNullable<VehicleHistory['service_plan']>[number]) => {
    if (!h) return none
    const parts: string[] = []
    if (h.vehicle.has_odometer && it.interval_km !== null) parts.push(fmt.distance(it.interval_km, h.vehicle.odometer_unit))
    if (it.interval_hours !== null) parts.push(fmt.hours(it.interval_hours))
    if (it.interval_months !== null) parts.push(t('reminders:due.intervalMonths', { count: it.interval_months }))
    return parts.length > 0 ? parts.join(' / ') : none
  }

  return (
    <div className="mx-auto max-w-4xl px-4 py-6 print:max-w-none print:bg-white print:p-0 print:text-black">
      <div className="mb-6 flex flex-wrap items-center gap-3 rounded-lg border border-zinc-800 bg-zinc-900 p-3 print:hidden">
        <Link to={`/vehicles/${vehicleId}/history`} className="focus-ring inline-flex items-center gap-1 text-sm text-sky-300 hover:underline">
          <ArrowLeft size={15} />
          {t('history.back')}
        </Link>
        <span className="flex-1" />
        {seesCosts && <Checkbox label={t('history.includeCosts')} checked={costs} onChange={setCosts} />}
        {seesNotes && <Checkbox label={t('history.includeNotes')} checked={notes} onChange={setNotes} />}
        {photoUrl && <Checkbox label={t('history.includePhoto')} checked={photo} onChange={setPhoto} />}
        <Button variant="primary" onClick={() => { window.print() }}>
          <Printer size={15} />
          {t('history.print')}
        </Button>
        <a href={exportUrl('pdf')} download className="focus-ring inline-flex h-10 items-center gap-2 rounded-md border border-zinc-700 px-3 text-sm hover:bg-zinc-800">
          <Download size={15} />
          {t('history.downloadPdf')}
        </a>
        {canMail && (
          <Button onClick={() => { mailPdf.mutate() }} disabled={!user.email_confirmed || mailPdf.isPending}>
            <Mail size={15} />
            {t('history.sendEmail')}
          </Button>
        )}
        <a href={exportUrl('json')} download className="focus-ring inline-flex h-10 items-center gap-2 rounded-md border border-zinc-700 px-3 text-sm hover:bg-zinc-800">
          <Download size={15} />
          {t('history.downloadJson')}
        </a>
        <a href={exportUrl('csv')} download className="focus-ring inline-flex h-10 items-center gap-2 rounded-md border border-zinc-700 px-3 text-sm hover:bg-zinc-800">
          <Download size={15} />
          {t('history.downloadCsv')}
        </a>
      </div>
      {canMail && !user.email_confirmed && (
        <div className="mb-4 print:hidden">
          <Notice>
            {t('history.emailNeedsConfirmed')}{' '}
            <Link to="/settings/notifications" className="text-sky-300 hover:underline">{t('history.emailSettings')}</Link>
          </Notice>
        </div>
      )}
      {(mailPdf.isError || mailPdf.data) && (
        <div className="mb-4 print:hidden">
          {mailPdf.isError && <ErrorBanner message={errorText(mailPdf.error)} />}
          {mailPdf.data?.ok && <Notice tone="emerald">{t('history.emailSent', { email: user.email })}</Notice>}
          {mailPdf.data && !mailPdf.data.ok && <ErrorBanner message={t(`errors:${mailPdf.data.error ?? 'email.failed'}`)} />}
        </div>
      )}
      {history.isPending && <Loading />}
      {history.isError && <ErrorBanner message={errorText(history.error)} />}
      {h && (
        <article className="space-y-8 text-sm print:text-[11pt]">
          <header className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3 border-b border-zinc-800 pb-4 print:flex-nowrap print:border-black">
            <div className="flex min-w-0 items-start gap-4">
              {photo && photoUrl && (
                <img src={photoUrl} alt={`${h.vehicle.make} ${h.vehicle.model}`} className="h-20 w-28 shrink-0 rounded-md border border-zinc-800 object-cover sm:h-24 sm:w-32 print:border-gray-400" />
              )}
              <div className="min-w-0">
                <div className="text-xs uppercase tracking-wide text-zinc-400 print:text-black">{branding.name || BRAND} · {t('history.title')}</div>
                <h1 className="mt-1 text-2xl font-semibold print:text-black">{h.vehicle.make} {h.vehicle.model}</h1>
                <p className="text-zinc-400 print:text-black">{t('history.generated', { date: fmt.date(new Date().toISOString().slice(0, 10)) })}</p>
              </div>
            </div>
            {(branding.logo_url || contactLines.length > 0) && (
              <div className="space-y-2 text-xs text-zinc-400 sm:text-right print:text-right print:text-black">
                {branding.logo_url && <img src={branding.logo_url} alt={branding.name} className="max-h-16 max-w-48 object-contain sm:ml-auto print:ml-auto" />}
                {contactLines.length > 0 && (
                  <address className="whitespace-pre-line not-italic">{contactLines.join('\n')}</address>
                )}
              </div>
            )}
          </header>

          <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.profile')}</h2>
            <dl className="grid grid-cols-2 gap-x-6 gap-y-1 sm:grid-cols-3">
              {[
                [t('vehicles:fields.vehicleType'), t(`vehicles:vehicleType.${knownVehicleType(h.vehicle.vehicle_type)}`)],
                [t('vehicles:fields.chassisCode'), h.vehicle.chassis_code || none],
                [t('vehicles:fields.engineCode'), h.vehicle.engine_code || none],
                [t('vehicles:fields.displacement'), h.vehicle.displacement_cc != null ? fmt.displacement(h.vehicle.displacement_cc, h.vehicle.displacement_unit) : none],
                [t('vehicles:fields.power'), h.vehicle.power_kw != null ? fmt.power(powerW(h.vehicle) ?? 0, h.vehicle.power_unit) : none],
                [t('vehicles:fields.fuelType'), h.vehicle.fuel_type ? t(`vehicles:fuel.${h.vehicle.fuel_type}`) : none],
                [t('vehicles:fields.hsnTsn'), h.vehicle.hsn || h.vehicle.tsn ? `${h.vehicle.hsn ?? '—'} / ${h.vehicle.tsn ?? '—'}` : none],
                [t('vehicles:fields.modelYear'), h.vehicle.model_year ?? none],
                ...(seesIds ? [[t('vehicles:fields.vin'), h.vehicle.vin ?? none], [t('vehicles:fields.licensePlate'), h.vehicle.license_plate ?? none]] : []),
                ...(h.vehicle.has_odometer ? [[t('vehicles:fields.odometer'), fmt.distance(h.vehicle.current_odometer_km, h.vehicle.odometer_unit)]] : []),
                ...h.vehicle.hour_meters.map((m) => [m.name, fmt.hours(m.current_hours)]),
              ].map(([label, value]) => (
                <div key={String(label)}>
                  <dt className="text-xs text-zinc-400 print:text-black">{label}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
          </section>

          <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.specs')}</h2>
            <dl className="divide-y divide-zinc-800 print:divide-gray-300">
              {specRows.map(([label, value], i) => (
                <div key={`${String(i)}-${label}`} className="break-inside-avoid py-1 sm:flex sm:gap-4">
                  <dt className="font-medium sm:w-56 sm:shrink-0">{label}</dt>
                  <dd className="min-w-0">{value}</dd>
                </div>
              ))}
            </dl>
          </section>

          {h.service_plan && h.service_plan.length > 0 && <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.servicePlan')}</h2>
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left">
                <thead>
                  <tr className="border-b border-zinc-800 text-xs text-zinc-400 print:border-gray-300 print:text-black">
                    <th scope="col" className="py-1 pr-4 align-top font-normal">{t('history.planService')}</th>
                    <th scope="col" className="py-1 pr-4 align-top font-normal">{t('history.planInterval')}</th>
                    {planHasNotes && <th scope="col" className="py-1 align-top font-normal">{t('history.planNote')}</th>}
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-800 print:divide-gray-300">
                  {h.service_plan.map((it) => (
                    <tr key={it.category_key || it.category_name} className="break-inside-avoid">
                      <td className="py-1 pr-4 align-top font-medium">{it.category_key ? t(`service:categories.${it.category_key}`) : it.category_name}</td>
                      <td className="py-1 pr-4 align-top tabular-nums">{planInterval(it)}</td>
                      {planHasNotes && <td className="py-1 align-top">{it.note}</td>}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>}

          {seesServices && <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.services')}</h2>
            {h.service_logs.length === 0 && <p className="text-zinc-400">{t('history.noServices')}</p>}
            <div className="space-y-3">
              {h.service_logs.map((l) => (
                <div key={l.id} className="break-inside-avoid border-b border-zinc-800 pb-2 print:border-gray-400">
                  <div className="flex justify-between font-medium">
                    <span>{[fmt.date(l.service_date), entryReading(fmt, h.vehicle.odometer_unit, l.odometer_km, l.odometer_recorded, l.meter_readings)].filter(Boolean).join(' · ')}</span>
                    {l.total_cents !== undefined && <span className="tabular-nums">{fmt.money(l.total_cents)}</span>}
                  </div>
                  <ul className="ml-4 list-disc">
                    {l.items.map((it, i) => {
                      const label = itemLabel(it.category, it.name)
                      const cat = it.axle ? `${label} (${t(`service:axle.${it.axle}`)})` : label
                      return (
                        <li key={i}>
                          {[cat, it.brand, it.specification, it.quantity_ml !== null && it.quantity_unit ? fmt.quantity(it.quantity_ml, it.quantity_unit) : null, it.oem_part_number, it.aftermarket_part_number].filter(Boolean).join(' · ')}
                          {it.cost_cents !== undefined && it.cost_cents !== null && <span className="tabular-nums"> — {fmt.money(it.cost_cents)}</span>}
                        </li>
                      )
                    })}
                    {l.extra_cost_cents !== undefined && l.extra_cost_cents > 0 && (
                      <li>
                        {l.extra_cost_label?.trim() || t('service:fields.extraCost')}
                        <span className="tabular-nums"> — {fmt.money(l.extra_cost_cents)}</span>
                      </li>
                    )}
                  </ul>
                  {l.notes && <RichText text={l.notes} className="mt-1 text-zinc-400 print:text-black" />}
                </div>
              ))}
            </div>
          </section>}

          {seesRepairs && <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.repairs')}</h2>
            {h.repairs.length === 0 && <p className="text-zinc-400">{t('history.noRepairs')}</p>}
            <div className="space-y-4">
              {h.repairs.map((r) => (
                <div key={r.id} className="break-inside-avoid border-b border-zinc-800 pb-3 print:border-gray-400">
                  <div className="flex justify-between font-medium">
                    <span>{[fmt.date(r.completed_on), entryReading(fmt, h.vehicle.odometer_unit, r.completion_odometer_km, r.completion_odometer_recorded, r.completion_meter_readings), r.title].filter(Boolean).join(' · ')}</span>
                    {r.parts_total_cents !== undefined && <span className="tabular-nums">{fmt.money(r.parts_total_cents)}</span>}
                  </div>
                  {r.fault_codes.length > 0 && <p className="font-mono text-xs">{r.fault_codes.join(', ')}</p>}
                  {r.symptom && <div><span className="text-zinc-400 print:text-black">{t('repairs:fields.symptom')}:</span> <RichText text={r.symptom} inline /></div>}
                  {r.root_cause && <div><span className="text-zinc-400 print:text-black">{t('repairs:fields.rootCause')}:</span> <RichText text={r.root_cause} inline /></div>}
                  {r.torque_specs.length > 0 && <p>{r.torque_specs.map((ts) => `${ts.label} ${fmt.torque(ts.value_nm)}${ts.note ? ` (${ts.note})` : ''}`).join('; ')}</p>}
                  {r.parts.length > 0 && (
                    <ul className="ml-4 list-disc">
                      {r.parts.map((p, i) => (
                        <li key={i}>
                          {`${fmt.number(p.quantity)} × ${p.name}`} {[p.oem_part_number, p.aftermarket_brand, p.aftermarket_part_number].filter(Boolean).join(' · ')}
                          {p.unit_cost_cents !== undefined && p.unit_cost_cents !== null && <span className="tabular-nums"> — {fmt.money(p.unit_cost_cents * p.quantity)}</span>}
                        </li>
                      ))}
                    </ul>
                  )}
                  {r.procedure_notes && <RichText text={r.procedure_notes} className="mt-1 text-zinc-400 print:text-black" />}
                  {r.total_minutes > 0 && (
                    <p><span className="text-zinc-400 print:text-black">{t('repairs:workLog.totalTime')}{':'}</span> <span className="tabular-nums">{fmt.duration(r.total_minutes)}</span></p>
                  )}
                  {r.work_log.length > 0 && (
                    <div className="mt-1">
                      <p className="text-zinc-400 print:text-black">{t('repairs:sections.workLog')}{':'}</p>
                      <ul className="ml-4 list-disc">
                        {r.work_log.map((w, i) => (
                          <li key={i}>
                            <span className="tabular-nums">{fmt.date(w.logged_on)}</span>
                            {w.duration_minutes != null && <span className="tabular-nums">{' ('}{fmt.duration(w.duration_minutes)}{')'}</span>}
                            {w.note && <>{' — '}<RichText text={w.note} inline /></>}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </div>
              ))}
            </div>
          </section>}

          {h.accessories && h.accessories.length > 0 && <section>
            <h2 className="mb-2 text-base font-semibold">{t('accessories:title')}</h2>
            <div className="space-y-3">
              {h.accessories.map((a) => (
                <div key={a.id} className="break-inside-avoid border-b border-zinc-800 pb-2 print:border-gray-400">
                  <div className="flex justify-between gap-3 font-medium">
                    <span>{[a.name, [a.manufacturer, a.model].filter(Boolean).join(' '), a.part_number].filter(Boolean).join(' · ')}</span>
                    {a.total_cents !== undefined && <span className="tabular-nums">{fmt.money(a.total_cents)}</span>}
                  </div>
                  <p>
                    {[
                      a.removed_on ? t('accessories:installedToRemoved', { from: fmt.date(a.installed_on), to: fmt.date(a.removed_on) }) : t('accessories:installedOn', { date: fmt.date(a.installed_on) }),
                      entryReading(fmt, h.vehicle.odometer_unit, a.installed_odometer_km, a.installed_odometer_km !== null, a.installed_meter_readings),
                      a.supplier,
                      a.warranty_until ? t('accessories:warrantyUntil', { date: fmt.date(a.warranty_until) }) : null,
                    ].filter(Boolean).join(' · ')}
                  </p>
                  {a.removed_on && (a.removed_odometer_km != null || (a.removed_meter_readings ?? []).length > 0 || (a.refund_cents ?? 0) > 0) && (
                    <p>
                      {t('accessories:removedLine', {
                        date: fmt.date(a.removed_on),
                        details: [
                          entryReading(fmt, h.vehicle.odometer_unit, a.removed_odometer_km ?? 0, a.removed_odometer_km != null, a.removed_meter_readings ?? []),
                          (a.refund_cents ?? 0) > 0 ? t('accessories:refundBack', { amount: fmt.money(a.refund_cents ?? 0) }) : null,
                        ].filter(Boolean).join(' · '),
                      })}
                    </p>
                  )}
                  {a.notes && <RichText text={a.notes} className="mt-1 text-zinc-400 print:text-black" />}
                </div>
              ))}
            </div>
          </section>}

          {h.tyre_sets && h.tyre_sets.length > 0 && <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.tyreSets')}</h2>
            <div className="space-y-3">
              {h.tyre_sets.map((ts) => {
                const details = tyreSetDetails(ts, h.vehicle.has_odometer, h.vehicle.odometer_unit, fmt, t)
                const tread = tyreTreadLine(ts.latest_tread, fmt, t)
                // Tyres and wheels (API level 31); older exports only have the tyres.
                const cost = ts.total_cents ?? ts.purchase_cost_cents
                return (
                  <div key={ts.id} className="break-inside-avoid border-b border-zinc-800 pb-2 print:border-gray-400">
                    <div className="flex justify-between gap-3 font-medium">
                      <span>{tyreSetTitle(ts, t)}</span>
                      {cost != null && <span className="tabular-nums">{fmt.money(cost)}</span>}
                    </div>
                    {details && <p>{details}</p>}
                    {tread && <p>{tread}</p>}
                    {ts.notes && <RichText text={ts.notes} className="mt-1 text-zinc-400 print:text-black" />}
                  </div>
                )
              })}
            </div>
          </section>}

          {h.spare_wheel && <section>
            <h2 className="mb-2 text-base font-semibold">{t('tyres:spare.title')}</h2>
            <div className="break-inside-avoid border-b border-zinc-800 pb-2 print:border-gray-400">
              <div className="flex justify-between gap-3 font-medium">
                <span>{spareWheelTitle(h.spare_wheel, t)}</span>
                {h.spare_wheel.purchase_cost_cents != null && <span className="tabular-nums">{fmt.money(h.spare_wheel.purchase_cost_cents)}</span>}
              </div>
              {spareDetails && <p>{spareDetails}</p>}
              {h.spare_wheel.notes && <RichText text={h.spare_wheel.notes} className="mt-1 text-zinc-400 print:text-black" />}
            </div>
          </section>}

          {h.tyre_swaps && h.tyre_swaps.length > 0 && <section>
            <h2 className="mb-2 text-base font-semibold">{t('history.tyreSwaps')}</h2>
            <div className="space-y-3">
              {h.tyre_swaps.map((sw) => {
                const setsLine = tyreSwapSetsLine(sw, t)
                return (
                  <div key={sw.id} className="break-inside-avoid border-b border-zinc-800 pb-2 print:border-gray-400">
                    <div className="font-medium">
                      {[fmt.date(sw.swapped_on), entryReading(fmt, h.vehicle.odometer_unit, sw.odometer_km, sw.odometer_km !== null, sw.meter_readings)].filter(Boolean).join(' · ')}
                    </div>
                    {setsLine && <p>{setsLine}</p>}
                    {sw.notes && <RichText text={sw.notes} className="mt-1 text-zinc-400 print:text-black" />}
                  </div>
                )
              })}
            </div>
          </section>}
        </article>
      )}
    </div>
  )
}

/** Splits a "Label: value" spec line at its first ": "; a line without one is a label only. */
function splitSpecLine(line: string): [string, string] {
  const i = line.indexOf(': ')
  return i < 0 ? [line, ''] : [line.slice(0, i), line.slice(i + 2)]
}
