import { expect, it } from 'vitest'

import type { SalesReport } from '../../api/generated/model'
import { defaultRange, periodLabel, periodsCsv, productsCsv } from './report'

const report: SalesReport = {
  from: '2026-11-01',
  to: '2026-11-30',
  groupBy: 'day',
  totals: { saleCount: 1, totalCents: 123405, vatCents: 7 },
  periods: [{ start: '2026-11-01', saleCount: 1, totalCents: 123405, vatCents: 7 }],
  payments: [],
  topProducts: [
    { productId: 'a', productName: '=HYPERLINK("x")', unit: 'kg', quantityMilli: 2500, totalCents: 250 },
    { productId: 'b', productName: 'Ovos; "da quinta"', unit: 'duzia', quantityMilli: 3000, totalCents: 840 },
    { productId: 'c', productName: '@soma', unit: 'un', quantityMilli: 1000, totalCents: 5 },
  ],
}

it('exports the periods for a spreadsheet in Portuguese: semicolons, decimal commas and a BOM', () => {
  expect(periodsCsv(report)).toBe('\uFEFFDia;Vendas;Total (EUR);IVA incluído (EUR)\r\n01/11/2026;1;1234,05;0,07\r\n')
})

it('never exports a product name that a spreadsheet would run as a formula', () => {
  expect(productsCsv(report).split('\r\n').slice(1, 4)).toEqual([
    `"'=HYPERLINK(""x"")";2,5;kg;2,50`,
    '"Ovos; ""da quinta""";3;dúzia;8,40',
    "'@soma;1;unidade;0,05",
  ])
})

it.each([
  ['day', '2026-03-01', '2026-01-31'],
  // Wednesday: eleven weeks before its Monday.
  ['week', '2026-12-02', '2026-09-14'],
  // Sunday belongs to the week that started six days before.
  ['week', '2026-12-06', '2026-09-14'],
  ['month', '2026-12-31', '2026-01-01'],
  ['month', '2027-02-28', '2026-03-01'],
] as const)('the default range by %s up to %s starts on %s', (groupBy, today, from) => {
  expect(defaultRange(groupBy, today)).toEqual({ from, to: today })
})

it('labels each kind of period', () => {
  expect(periodLabel('2026-11-23', 'day')).toBe('23/11/2026')
  expect(periodLabel('2026-11-23', 'week')).toBe('Semana de 23/11/2026')
  expect(periodLabel('2026-11-01', 'month')).toBe('novembro de 2026')
})
