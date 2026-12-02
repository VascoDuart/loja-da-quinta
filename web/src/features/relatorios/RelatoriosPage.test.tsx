import { fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { beforeEach, expect, it, vi } from 'vitest'

import type { SalesReport } from '../../api/generated/model'
import { routes } from '../../app/routes'
import { addDays, lisbonToday } from '../../shared/lib/format'
import { problem, server, signedInAs } from '../../test/msw'
import { renderApp } from '../../test/render'
import { defaultRange } from './report'

const today = lisbonToday()
let asked: string[]

beforeEach(() => {
  asked = []
  server.use(
    signedInAs('gestor'),
    http.get('*/api/v1/reports/sales', ({ request }) => {
      const q = new URL(request.url).searchParams
      asked.push(`${q.get('groupBy')} ${q.get('from')} ${q.get('to')}`)
      const empty: SalesReport = {
        from: q.get('from') ?? '',
        to: q.get('to') ?? '',
        groupBy: q.get('groupBy') as SalesReport['groupBy'],
        totals: { saleCount: 0, totalCents: 0, vatCents: 0 },
        periods: [],
        payments: [],
        topProducts: [],
      }
      return HttpResponse.json(empty)
    }),
  )
})

const open = () =>
  renderApp(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ['/app/relatorios'] })} />)

it('asks for the default range of each grouping', async () => {
  open()
  await screen.findByText('Não há vendas neste intervalo.')
  await userEvent.setup().click(screen.getByRole('radio', { name: 'Mês' }))
  const month = defaultRange('month', today)
  await vi.waitFor(() => expect(asked).toEqual([`day ${addDays(today, -29)} ${today}`, `month ${month.from} ${today}`]))
})

it('does not ask for a range the wrong way round, and says why', async () => {
  open()
  await screen.findByText('Não há vendas neste intervalo.')
  fireEvent.change(screen.getByLabelText('Até'), { target: { value: addDays(today, -60) } })
  expect(screen.getByRole('alert')).toHaveTextContent('O dia inicial tem de ser anterior ou igual ao dia final.')
  expect(screen.queryByText('Não há vendas neste intervalo.')).not.toBeInTheDocument()
  expect(asked).toHaveLength(1)
})

it("shows the API's message when it refuses the range", async () => {
  server.use(http.get('*/api/v1/reports/sales', () => problem(422, 'Um relatório cobre no máximo 2 anos.')))
  open()
  expect(await screen.findByRole('alert')).toHaveTextContent('Um relatório cobre no máximo 2 anos.')
})

it('shows the totals, the ranking and the table with the numbers of the chart', async () => {
  server.use(
    http.get('*/api/v1/reports/sales', () =>
      HttpResponse.json({
        from: '2026-11-01',
        to: '2026-11-02',
        groupBy: 'day',
        totals: { saleCount: 1, totalCents: 1190, vatCents: 68 },
        periods: [
          { start: '2026-11-01', saleCount: 1, totalCents: 1190, vatCents: 68 },
          { start: '2026-11-02', saleCount: 0, totalCents: 0, vatCents: 0 },
        ],
        payments: [
          { payment: 'numerario', saleCount: 1, totalCents: 1190 },
          { payment: 'mbway', saleCount: 0, totalCents: 0 },
        ],
        topProducts: [{ productId: 'p', productName: 'Ovos', unit: 'duzia', quantityMilli: 3000, totalCents: 1190 }],
      } satisfies SalesReport),
    ),
  )
  open()
  const products = await screen.findByRole('list', { name: 'Produtos que mais venderam' })
  expect(within(products).getByRole('listitem')).toHaveTextContent('Ovos3 dúzias11,90 €')
  expect(screen.getByRole('list', { name: 'Totais por método de pagamento' })).toHaveTextContent('MB Way0 vendas0,00 €')
  expect(screen.getByRole('row', { name: /01\/11\/2026/, hidden: true })).toHaveTextContent('11,90 €')
})
