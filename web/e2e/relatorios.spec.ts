import { expect, test } from '@playwright/test'

import { formatDate, lisbonToday } from '../src/shared/lib/format'
import { axeInBothSchemes, openSale, prepareSaleProduct, sellOneKilo, voidSale } from './sales'

/**
 * Sales reports (UC-08) end to end. Staging holds sales of other tests and of
 * earlier deploys, so no total is fixed: the test records a sale of its own
 * internal product ("E2E Relatorio <device>"), checks that today shows sales,
 * and voids it, so that it stops counting.
 */
test('the manager sees today in the sales report and exports it', async ({ browser, page }, testInfo) => {
  const name = `E2E Relatorio ${testInfo.project.name}`
  await prepareSaleProduct(browser, page, name)
  const clerk = await openSale(browser)
  const number = await sellOneKilo(clerk.page, name)
  await clerk.context.close()

  await page.goto('/app/relatorios')
  await expect(page.getByTestId('relatorio-vendas')).toHaveText(/^[1-9]\d*$/)
  await expect(page.getByRole('heading', { name: 'Vendas por dia' })).toBeVisible()
  await page.getByText('Ver os valores em tabela').click()
  const today = page.getByRole('row', { name: new RegExp(`^${formatDate(lisbonToday())} `) })
  await expect(today.getByRole('cell').nth(1)).not.toHaveText('0,00 €')
  await expect(page.getByRole('list', { name: 'Totais por método de pagamento' })).toContainText('Numerário')
  await expect(
    page.getByRole('list', { name: 'Produtos que mais venderam' }).getByRole('listitem').first(),
  ).toBeVisible()
  // With data on screen and the table open, in light and in dark mode.
  await axeInBothSchemes(page)

  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Exportar períodos (CSV)' }).click()
  expect((await download).suggestedFilename()).toMatch(/^vendas-por-dia_[\d-]{10}_[\d-]{10}\.csv$/)

  await page.getByRole('radio', { name: 'Mês' }).check()
  await expect(page.getByRole('heading', { name: 'Vendas por mês' })).toBeVisible()

  await page.goto('/app/vendas')
  await voidSale(page, number)
})
