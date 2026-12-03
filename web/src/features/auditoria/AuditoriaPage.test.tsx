import { fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { beforeEach, expect, it } from 'vitest'

import type { AuditEvent, AuditPage, ManagedUser } from '../../api/generated/model'
import { routes } from '../../app/routes'
import { addDays, formatEuro, lisbonToday } from '../../shared/lib/format'
import { server, signedInAs } from '../../test/msw'
import { renderApp } from '../../test/render'
import { describe as details } from './audit'

const today = lisbonToday()

const ana: ManagedUser = {
  id: 'u-ana',
  email: 'ana@quinta.pt',
  name: 'Ana',
  role: 'gestor',
  active: true,
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-01T10:00:00Z',
}

const event = (id: number, over: Partial<AuditEvent> = {}): AuditEvent => ({
  id,
  createdAt: '2026-12-01T10:00:00Z',
  actorId: 'u-ana',
  action: 'session.login',
  entity: 'session',
  entityId: 'u-ana',
  ip: '203.0.113.9',
  metadata: {},
  ...over,
})

// A failed login: no author and, after 90 days, no IP.
const failedLogin: AuditEvent = {
  id: 1,
  createdAt: '2026-11-30T10:00:00Z',
  action: 'session.login_failed',
  entity: 'session',
  metadata: {},
}

let asked: URLSearchParams[]

beforeEach(() => {
  asked = []
  server.use(
    signedInAs('gestor'),
    http.get('*/api/v1/users', () => HttpResponse.json([ana])),
    http.get('*/api/v1/audit', ({ request }) => {
      const params = new URL(request.url).searchParams
      asked.push(params)
      const page: AuditPage = params.get('before')
        ? { items: [failedLogin] }
        : { items: [event(3), event(2, { action: 'session.logout' })], nextBefore: 2 }
      return HttpResponse.json(page)
    }),
  )
})

function renderAt(path = '/app/auditoria') {
  renderApp(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />)
}

it('shows the events of the last 7 days with the user name, and loads the next page with the filters', async () => {
  const user = userEvent.setup()
  renderAt()
  const list = await screen.findByRole('list', { name: 'Eventos' })
  expect(await within(list).findAllByText('Ana')).toHaveLength(2)
  expect(asked[0]?.get('from')).toBe(addDays(today, -6))
  expect(asked[0]?.get('to')).toBe(today)

  await user.selectOptions(screen.getByLabelText('Entidade'), 'session')
  await within(list).findAllByText('Ana')
  await user.click(await screen.findByRole('button', { name: 'Carregar mais' }))

  expect(await within(list).findByText('Início de sessão falhado')).toBeInTheDocument()
  expect(within(list).getByText('Desconhecido')).toBeInTheDocument()
  expect(within(list).getByText(/Sem IP/)).toBeInTheDocument()
  const last = asked.at(-1)
  expect(last?.get('before')).toBe('2')
  expect(last?.get('entity')).toBe('session')
  expect(screen.queryByRole('button', { name: 'Carregar mais' })).not.toBeInTheDocument()
})

it('does not ask the API for a period that ends before it starts', async () => {
  renderAt()
  await screen.findByRole('list', { name: 'Eventos' })
  const before = asked.length
  fireEvent.change(screen.getByLabelText('De'), { target: { value: addDays(today, 1) } })
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'A data de início tem de ser anterior ou igual à data de fim.',
  )
  expect(asked.length).toBe(before)
})

it('describes an edit as before → after, in the units of the shop', () => {
  const lines = details(
    event(9, {
      action: 'product.updated',
      entity: 'product',
      metadata: {
        name: 'Laranja',
        changes: { priceCents: { from: 120, to: 321 }, isPublic: { from: true, to: false } },
      },
    }),
  )
  expect(lines).toEqual([
    `Preço: ${formatEuro(120)} → ${formatEuro(321)}`,
    'No catálogo público: Sim → Não',
    'Nome: Laranja',
  ])

  const adjusted = details(
    event(10, {
      action: 'stock_lot.adjusted',
      entity: 'stock_lot',
      metadata: {
        type: 'quebra',
        unit: 'kg',
        quantityMilli: -1500,
        reason: 'Podre',
        leftMilli: { from: 5000, to: 3500 },
      },
    }),
  )
  expect(adjusted).toEqual(['Quantidade: -1,500 kg', 'No lote: 5,000 kg → 3,500 kg', 'Tipo: Quebra', 'Motivo: Podre'])
})
