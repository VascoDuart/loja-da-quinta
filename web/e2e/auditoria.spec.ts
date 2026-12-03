import { expect, test } from '@playwright/test'

import { login } from './accounts'
import { axeInBothSchemes } from './sales'

/**
 * Audit log (UC-11) end to end. It only reads: the login of the test itself
 * is the event it looks for, so nothing piles up in staging beyond what any
 * login leaves. Other devices log in with the same account at the same time,
 * so the test never relies on the order of the events.
 */
test('the manager finds their own login in the audit log', async ({ page }) => {
  await login(page, 'gestor', '/app/auditoria')
  const events = page.getByRole('list', { name: 'Eventos' })
  // Without filters first: every kind of event, also those without an IP or
  // an author (the accounts created by the deploy).
  await expect(events.getByRole('listitem').first()).toBeVisible()

  await page.getByLabel('Entidade').selectOption({ label: 'Sessões' })
  const logins = events.getByRole('listitem').filter({ hasText: 'Início de sessão' }).filter({ hasText: 'IP ' })
  await expect(logins.first()).toBeVisible()
  await expect(logins.first()).toContainText('Sessões')

  // With events on screen, in light and in dark mode.
  await axeInBothSchemes(page)
})
