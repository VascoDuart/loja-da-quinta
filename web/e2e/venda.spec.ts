import AxeBuilder from '@axe-core/playwright'
import { type Browser, expect, type Page, test, type TestInfo } from '@playwright/test'

import { addDays, lisbonToday } from '../src/shared/lib/format'
import { login } from './accounts'
import { ensureProduct } from './products'
import { openAdjustments, registerLot, remaining, writeOffExpiredLots } from './stock'

/**
 * Counter sale (UC-06) end to end. It also runs against staging, where sales,
 * lots and movements are never deleted, so:
 *
 * - each device always uses the same internal product ("E2E Venda <device>",
 *   2,50 € / kg), never the public one the catalog tests check;
 * - each run sells 1 kg and the manager voids that sale (UC-07), which puts
 *   the kilo back in the same lot, so the lot never runs out; the sale stays
 *   on record as voided, and voided sales do not count in the reports;
 * - a lot is only registered when there is none within its expiry date with
 *   at least 1 kg, and it lasts 90 days; expired test lots are written off.
 */
test.describe.configure({ mode: 'serial' })

const productName = (info: TestInfo) => `E2E Venda ${info.project.name}`

const validLots = (page: Page) => page.getByRole('radio', { name: /^Validade [\d/]+ · restam/ })

/**
 * Leaves the test product with a sellable lot holding at least 1 kg (the one
 * FEFO sells first). The page ends signed in as the manager, on the product's
 * adjustments.
 */
async function prepare(browser: Browser, page: Page, info: TestInfo) {
  const name = productName(info)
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
  return name
}

/** The clerk's sale screen, with the products loaded. */
async function openSale(browser: Browser) {
  const context = await browser.newContext()
  const page = await context.newPage()
  await login(page, 'funcionario', '/app/venda')
  await expect(page.getByRole('list', { name: 'Resultados da pesquisa' }).getByRole('button').first()).toBeVisible()
  return { context, page }
}

/** No WCAG 2.1 AA problems on the page as it is now, in light and in dark mode. */
async function axeInBothSchemes(page: Page) {
  await page.waitForLoadState('networkidle')
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme })
    const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()
    expect(results.violations.map((v) => `${colorScheme} ${v.id}: ${v.help}`)).toEqual([])
  }
  await page.emulateMedia({ colorScheme: null })
}

test('the clerk records a sale of 1 kg and the manager voids it, putting the stock back', async ({
  browser,
  page,
}, testInfo) => {
  const name = await prepare(browser, page, testInfo)
  const before = await remaining(validLots(page).first())

  const clerk = await openSale(browser)
  const sale = clerk.page
  await sale.getByLabel('Pesquisar produto').fill(name)
  await sale.getByRole('button', { name: new RegExp(`^${name}.*Juntar$`) }).click()
  await sale.getByLabel(`${name} (kg)`).fill('1')
  await sale.getByLabel('Numerário').check()
  await expect(sale.getByTestId('venda-total')).toHaveText('2,50 €')
  await sale.getByRole('button', { name: 'Confirmar registo de venda' }).click()

  const heading = sale.getByRole('heading', { name: /^Venda V-\d+ registada$/ })
  await expect(heading).toBeVisible()
  const number = /V-\d+/.exec(await heading.innerText())?.[0] ?? ''
  await expect(sale.getByRole('table')).toContainText(name)
  await expect(sale.getByRole('table')).toContainText('2,50 €')
  await sale.getByRole('button', { name: 'Nova venda' }).click()
  await expect(sale.getByRole('button', { name: 'Confirmar registo de venda' })).toBeDisabled()
  await clerk.context.close()

  // FEFO took the kilo from the lot that expires first.
  await openAdjustments(page, name)
  await expect(validLots(page).first()).not.toHaveAccessibleName(new RegExp(`restam ${before} kg`))

  // The manager voids the sale: the kilo goes back to that same lot. The
  // screen is checked with axe here, in light and dark, because only now is
  // there surely a completed sale (with its button) and the void form open.
  await page.goto('/app/vendas')
  await expect(page.getByRole('button', { name: `Anular venda ${number}` })).toBeVisible()
  await axeInBothSchemes(page)
  await page.getByRole('button', { name: `Anular venda ${number}` }).click()
  await page.getByLabel('Motivo da anulação').fill('E2E: anular a venda de teste')
  await axeInBothSchemes(page)
  await page.getByRole('button', { name: 'Confirmar anulação' }).click()
  await expect(page.getByRole('status').filter({ hasText: `Venda ${number} anulada` })).toBeVisible()
  await expect(page.getByRole('button', { name: `Anular venda ${number}` })).toHaveCount(0)

  await openAdjustments(page, name)
  await expect(validLots(page).first()).toHaveAccessibleName(new RegExp(`restam ${before} kg`))
})

for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(`${colorScheme} mode`, () => {
    test.use({ colorScheme })

    test('/app/venda has no WCAG 2.1 AA problems, also with a line and an error showing', async ({
      browser,
      page,
    }, testInfo) => {
      const name = await prepare(browser, page, testInfo)
      const clerk = await openSale(browser)
      const sale = clerk.page
      await sale.emulateMedia({ colorScheme })
      const axe = async () => {
        await sale.waitForLoadState('networkidle')
        const results = await new AxeBuilder({ page: sale })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
          .analyze()
        expect(results.violations.map((v) => `${v.id}: ${v.help}`)).toEqual([])
      }
      await axe()
      await sale.getByLabel('Pesquisar produto').fill(name)
      await sale.getByRole('button', { name: new RegExp(`^${name}.*Juntar$`) }).click()
      // No quantity and no payment: the screen refuses without sending anything.
      await sale.getByRole('button', { name: 'Confirmar registo de venda' }).click()
      await expect(sale.getByRole('alert')).toBeVisible()
      await axe()
      await clerk.context.close()
    })
  })
}
