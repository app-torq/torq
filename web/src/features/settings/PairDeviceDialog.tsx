import { useEffect, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RefreshCw } from 'lucide-react'
import { api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { useErrorText } from '../../lib/errors'
import { isLocalAddress } from '../../lib/qr'
import type { DeviceLink } from '../../lib/types'
import { Button } from '../../components/Button'
import { Dialog } from '../../components/Dialog'
import { QrCode } from '../../components/QrCode'
import { ErrorBanner, Loading, Notice } from '../../components/ui'

/** Seconds as a countdown clock, "1:05". */
function clock(seconds: number): string {
  return `${String(Math.floor(seconds / 60))}:${String(seconds % 60).padStart(2, '0')}`
}

/**
 * A pairing code for the torq app as a QR code (#128): the app scans it on
 * its Connect or Sign-in screen and is signed in as this user. The code is
 * minted on open, works once and expires after a short while.
 */
export function PairDeviceDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation(['settings', 'common'])
  const errorText = useErrorText()
  const qc = useQueryClient()
  const mint = useMutation({
    mutationFn: () => api.post<DeviceLink>('/me/device-link'),
  })
  const { mutate: mintCode, data: link } = mint
  const [now, setNow] = useState(() => Date.now())

  // Once per open; a second request would replace the first code.
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return
    started.current = true
    mintCode()
  }, [mintCode])

  useEffect(() => {
    const id = setInterval(() => { setNow(Date.now()) }, 1000)
    return () => { clearInterval(id) }
  }, [])

  const left = link ? Math.max(0, Math.ceil((Date.parse(link.expires_at) - now) / 1000)) : 0
  const expired = link !== undefined && left === 0

  const close = () => {
    // A phone paired meanwhile shows up in the device list.
    void qc.invalidateQueries({ queryKey: queryKeys.sessions })
    onClose()
  }

  return (
    <Dialog
      open
      onClose={close}
      title={t('devices.pair.title')}
      footer={
        <>
          <Button disabled={mint.isPending} onClick={() => { mintCode() }}>
            <RefreshCw size={15} />
            {t('devices.pair.newCode')}
          </Button>
          <Button variant="primary" onClick={close}>{t('devices.pair.done')}</Button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-sm text-zinc-400">{t('devices.pair.intro')}</p>
        {mint.isError && <ErrorBanner message={errorText(mint.error)} onRetry={() => { mintCode() }} />}
        {mint.isPending && <Loading />}
        {link && (
          expired ? (
            <Notice tone="amber">{t('devices.pair.expired')}</Notice>
          ) : (
            <div className="flex flex-col items-center gap-2">
              <QrCode value={link.url} label={t('devices.pair.qrLabel')} className="w-56 rounded-md p-1" />
              <p className="break-all font-mono text-xs text-zinc-400">{link.server}</p>
              <p className="text-sm text-zinc-300">{t('devices.pair.timeLeft', { time: clock(left) })}</p>
            </div>
          )
        )}
        {link && isLocalAddress(link.server) && <Notice tone="amber">{t('devices.pair.localAddress', { server: link.server })}</Notice>}
      </div>
    </Dialog>
  )
}
