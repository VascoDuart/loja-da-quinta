import { fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { delay, http, HttpResponse } from 'msw'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { beforeEach, expect, it } from 'vitest'

import type { Sale, VoidSaleInput } from '../../api/generated/model'
import { routes } from '../../app/routes'
import { addDays, lisbonToday } from '../../shared/lib/format'
import { problem, server, signedInAs } from '../../test/msw'
import { renderApp } from '../../test/render'

const today = lisbonToday()

const sale = (id: string, number: string, status: Sale['status']): Sale => ({
  id,
  number,
  payment: 'numerario',
  status,
  totalCents: 250,
  vatCents: 14,
  createdAt: '2026-11-20T10:00:00Z',
  items: [
    {
      productId: 'p-batata',
      productName: 'Batata',
      unit: 'kg',
      quantityMilli: 1000,
      unitPriceCents: 250,
      vatRate: 6,
      lineTotalCents: 250,
      vatCents: 14,
    },
  ],
})

let sales: Sale[]
let posted: { id: string; body: VoidSaleInput }[]
let days: (string | null)[]

beforeEach(() => {
  sales = [sale('s-2', 'V-000002', 'concluida'), sale('s-1', 'V-000001', 'anulada')]
  posted = []
  days = []
  server.use(
    signedInAs('gestor'),
    http.get('*/api/v1/sales', ({ request }) => {
      days.push(new URL(request.url).searchParams.get('date'))
      return HttpResponse.json(sales)
    }),
    http.post('*/api/v1/sales/:id/void', async ({ params, request }) => {
      const id = params.id as string
      posted.push({ id, body: (await request.json()) as VoidSaleInput })
      await delay(30)
      sales = sales.map((s) => (s.id === id ? { ...s, status: 'anulada' } : s))
      return HttpResponse.json(sales.find((s) => s.id === id))
    }),
  )
})

function renderAt(path = '/app/vendas') {
  renderApp(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />)
}

/** Escreve num campo de uma vez (colar), como quem escreve depressa. */
async function fill(user: ReturnType<typeof userEvent.setup>, field: HTMLElement, text: string) {
  await user.clear(field)
  await user.click(field)
  await user.paste(text)
}

it('o gestor anula uma venda com motivo: envia o motivo sem espaços nas pontas e relê a lista', async () => {
  const user = userEvent.setup()
  renderAt()
  // Uma venda já anulada não tem botão.
  await user.click(await screen.findByRole('button', { name: 'Anular a venda V-000002' }))
  expect(screen.queryByRole('button', { name: 'Anular a venda V-000001' })).not.toBeInTheDocument()
  expect(days[0]).toBe(today)

  await fill(user, screen.getByLabelText('Motivo da anulação'), '  Cliente desistiu  ')
  await user.click(screen.getByRole('button', { name: 'Confirmar anulação' }))

  expect(await screen.findByRole('status')).toHaveTextContent(
    'Venda V-000002 anulada: o stock voltou aos lotes de onde saiu.',
  )
  expect(posted).toEqual([{ id: 's-2', body: { reason: 'Cliente desistiu' } }])
  const list = screen.getByRole('list', { name: 'Vendas' })
  expect(await within(list).findAllByText('Anulada')).toHaveLength(2)
  expect(screen.queryByRole('button', { name: /^Anular a venda/ })).not.toBeInTheDocument()
})

it('sem motivo não envia nada', async () => {
  const user = userEvent.setup()
  renderAt()
  await user.click(await screen.findByRole('button', { name: 'Anular a venda V-000002' }))
  await fill(user, screen.getByLabelText('Motivo da anulação'), '   ')
  await user.click(screen.getByRole('button', { name: 'Confirmar anulação' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Indica o motivo da anulação.')
  expect(posted).toEqual([])
})

it('se outro gestor já a anulou (409), mostra a mensagem da API e relê a lista', async () => {
  server.use(
    http.post('*/api/v1/sales/:id/void', () => {
      sales = sales.map((s) => ({ ...s, status: 'anulada' }))
      return problem(409, 'A venda V-000002 já foi anulada: o stock já tinha sido devolvido.')
    }),
  )
  const user = userEvent.setup()
  renderAt()
  await user.click(await screen.findByRole('button', { name: 'Anular a venda V-000002' }))
  const reads = days.length
  await fill(user, screen.getByLabelText('Motivo da anulação'), 'Engano no peso')
  await user.click(screen.getByRole('button', { name: 'Confirmar anulação' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('A venda V-000002 já foi anulada')
  expect(await within(screen.getByRole('list', { name: 'Vendas' })).findAllByText('Anulada')).toHaveLength(2)
  expect(days.length).toBeGreaterThan(reads)
})

it('outro dia pede as vendas desse dia', async () => {
  renderAt()
  await screen.findByRole('button', { name: 'Anular a venda V-000002' })
  sales = []
  const yesterday = addDays(today, -1)
  // Um campo de data muda de uma vez, pelo seletor do browser.
  fireEvent.change(screen.getByLabelText('Dia'), { target: { value: yesterday } })
  expect(await screen.findByText('Não há vendas neste dia.')).toBeInTheDocument()
  expect(days.at(-1)).toBe(yesterday)
})
