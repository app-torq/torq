import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LogOut } from 'lucide-react'
import { api } from '../lib/api'
import { Button } from '../components/Button'
import { LegalLinks } from '../components/LegalLinks'
import { Logo } from '../components/Logo'
import { SecurityPage } from '../features/settings/SecurityPage'
import { signedOut } from './signOut'

/** Shown instead of the app while the user must set up a second factor first. */
export function MfaSetupGate() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const logout = useMutation({
    mutationFn: () => api.post('/auth/logout'),
    onSettled: () => { signedOut(qc) },
  })
  return (
    <div className="mx-auto max-w-3xl px-4 py-6">
      <div className="mb-6 flex items-center justify-between gap-4">
        <Logo className="h-8" />
        <Button size="sm" onClick={() => { logout.mutate() }}>
          <LogOut size={15} />
          {t('actions.logout')}
        </Button>
      </div>
      <SecurityPage />
      <LegalLinks className="mt-8" />
    </div>
  )
}
