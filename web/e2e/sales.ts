import AxeBuilder from '@axe-core/playwright'
import { type Browser, expect, type Page } from '@playwright/test'

import { addDays, lisbonToday } from '../src/shared/lib/format'
import { login } from './accounts'
import { ensureProduct } from './products'
import { openAdjustments, registerLot, remaining, writeOffExpiredLots } from './stock'

/**
 * Helpers of the tests that record sales. Each of those tests uses its own
 * internal product (2,50 € / kg), one per device, and voids what it sells: on
 * staging nothing is ever deleted.
 */
export const validLots = (page: Page) => page.getByRole('radio', { name: /^Validade [\d/]+ · restam/ })

/**
 * Leaves the test product with a sellable lot holding at least 1 kg (the one
 * FEFO sells first). The page ends signed in as the manager, on the product's
 * adjustments.
 */
export async function prepareSaleProduct(browser: Browser, page: Page, name: string) {
  // Its own category: a product card shows its category, and products.spec
  // looks for its product by the text "E2E <device>".
  await ensureProduct(page, name, name)
  await writeOffExpiredLots(page, name)
  const valid = validLots(page)
  const usable = (await valid.count()) > 0 && Number((await remaining(valid.first())).replace(',', '.')) >= 1
  if (!usable) {
    const clerk = await browser.newContext()
    await registerLot(await clerk.newPage(), name, '10', addDays(lisbonToday(), 90))
    await clerk.close()
    await openAdjustments(page, name)
  }
  await expect(validLots(page).first()).toBeVisible()
}

/** The clerk's sale screen, with the products loaded. */
export async function openSale(browser: Browser) {
  const context = await browser.newContext()
  const page = await context.newPage()
  await login(page, 'funcionario', '/app/venda')
  await expect(page.getByRole('list', { name: 'Resultados da pesquisa' }).getByRole('button').first()).toBeVisible()
  return { context, page }
}

/** Sells 1 kg of the product for cash on the sale screen; returns the sale's number. */
export async function sellOneKilo(sale: Page, name: string): Promise<string> {
  await sale.getByLabel('Pesquisar produto').fill(name)
  await sale.getByRole('button', { name: new RegExp(`^${name}.*Juntar$`) }).click()
  await sale.getByLabel(`${name} (kg)`).fill('1')
  await sale.getByLabel('Numerário').check()
  await expect(sale.getByTestId('venda-total')).toHaveText('2,50 €')
  await sale.getByRole('button', { name: 'Confirmar registo de venda' }).click()
  const heading = sale.getByRole('heading', { name: /^Venda V-\d+ registada$/ })
  await expect(heading).toBeVisible()
  return /V-\d+/.exec(await heading.innerText())?.[0] ?? ''
}

/** The manager voids that sale (UC-07), which puts the stock back. */
export async function voidSale(page: Page, number: string) {
  await page.getByRole('button', { name: `Anular venda ${number}` }).click()
  await page.getByLabel('Motivo da anulação').fill('E2E: anular a venda de teste')
  await page.getByRole('button', { name: 'Confirmar anulação' }).click()
  await expect(page.getByRole('status').filter({ hasText: `Venda ${number} anulada` })).toBeVisible()
}

/** No WCAG 2.1 AA problems on the page as it is now, in light and in dark mode. */
export async function axeInBothSchemes(page: Page) {
  await page.waitForLoadState('networkidle')
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme })
    const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
    expect(results.violations.map((v) => `${colorScheme} ${v.id}: ${v.help}`)).toEqual([])
  }
  await page.emulateMedia({ colorScheme: null })
}
