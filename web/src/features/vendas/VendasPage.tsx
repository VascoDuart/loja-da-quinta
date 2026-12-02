import { useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useRef, useState } from 'react'

import { getGetStockOverviewQueryKey } from '../../api/generated/endpoints/inventory/inventory'
import { useListSales, voidSale } from '../../api/generated/endpoints/sales/sales'
import type { Payment, Sale } from '../../api/generated/model'
import { ApiError, errorMessage } from '../../api/http'
import { formatDate, formatEuro, formatQuantity, lisbonToday } from '../../shared/lib/format'
import { Alert, Button, Pill, TextField } from '../../shared/ui/ui'
import './VendasPage.css'

const paymentLabel: Record<Payment, string> = { numerario: 'Numerário', mbway: 'MB Way' }

const time = new Intl.DateTimeFormat('pt-PT', { timeZone: 'Europe/Lisbon', hour: '2-digit', minute: '2-digit' })

/**
 * Vendas de um dia (UC-07), só para o gestor: é aqui que se anula uma venda,
 * com motivo. A API devolve o stock aos lotes de onde saiu e recusa (409)
 * anular a mesma venda duas vezes, mesmo com dois gestores ao mesmo tempo.
 */
export default function VendasPage() {
  const queryClient = useQueryClient()
  const [today] = useState(lisbonToday)
  const [day, setDay] = useState(today)
  const sales = useListSales({ date: day })
  const list = sales.data?.status === 200 ? sales.data.data : undefined

  // Só uma anulação aberta de cada vez.
  const [voiding, setVoiding] = useState<string | null>(null)
  const [reason, setReason] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [done, setDone] = useState<string | null>(null)
  const [pending, setPending] = useState(false)
  const sending = useRef(false)

  function open(sale: Sale) {
    setVoiding(sale.id)
    setReason('')
    setError(null)
    setDone(null)
  }

  function close() {
    setVoiding(null)
    setError(null)
  }

  async function confirm(e: FormEvent<HTMLFormElement>, sale: Sale) {
    e.preventDefault()
    if (sending.current) return
    const why = reason.trim()
    if (!why) {
      setError('Indica o motivo da anulação.')
      return
    }
    sending.current = true
    setPending(true)
    setError(null)
    try {
      const res = await voidSale(sale.id, { reason: why })
      if (res.status === 200) {
        setDone(`Venda ${res.data.number} anulada: o stock voltou aos lotes de onde saiu.`)
        setVoiding(null)
        void sales.refetch()
        void queryClient.invalidateQueries({ queryKey: getGetStockOverviewQueryKey() })
      }
    } catch (err) {
      setError(errorMessage(err))
      // 409: outro gestor anulou-a entretanto; a lista mostra o estado atual.
      if (err instanceof ApiError && err.status === 409) void sales.refetch()
    } finally {
      sending.current = false
      setPending(false)
    }
  }

  return (
    <div className="vendas">
      <section className="vendas__card" aria-labelledby="vendas-dia">
        <h2 id="vendas-dia" className="vendas__title">
          Vendas de {day === today ? 'hoje' : formatDate(day)}
        </h2>
        <TextField
          className="vendas__day"
          label="Dia"
          type="date"
          name="day"
          max={today}
          value={day}
          onChange={(e) => {
            if (e.target.value) setDay(e.target.value)
            close()
            setDone(null)
          }}
        />
        {done && <Alert tone="info">{done}</Alert>}
        {sales.isPending && <p role="status">A carregar as vendas…</p>}
        {sales.isError && <Alert>{errorMessage(sales.error)}</Alert>}
        {list?.length === 0 && <p className="vendas__muted">Não há vendas neste dia.</p>}

        <ul className="vendas__list" aria-label="Vendas">
          {list?.map((sale) => (
            <li key={sale.id} className="vendas__sale">
              <div className="vendas__head">
                <strong>{sale.number}</strong>
                <span className="vendas__muted">{time.format(new Date(sale.createdAt))}</span>
                <span>{paymentLabel[sale.payment]}</span>
                <strong className="vendas__total">{formatEuro(sale.totalCents)}</strong>
                {sale.status === 'anulada' ? <Pill tone="bad">Anulada</Pill> : <Pill tone="ok">Concluída</Pill>}
              </div>
              <p className="vendas__muted">
                {sale.items
                  .map((it) => `${it.productName} ${formatQuantity(it.quantityMilli / 1000, it.unit)}`)
                  .join(' · ')}
              </p>

              {sale.status === 'concluida' && voiding !== sale.id && (
                <Button variant="secondary" onClick={() => open(sale)} aria-label={`Anular a venda ${sale.number}`}>
                  Anular venda
                </Button>
              )}

              {voiding === sale.id && (
                <form className="vendas__void" noValidate onSubmit={(e) => void confirm(e, sale)}>
                  <p className="vendas__muted">
                    O stock de cada linha volta ao lote de onde saiu. A venda fica no registo, marcada como anulada.
                  </p>
                  <TextField
                    label="Motivo da anulação"
                    name="reason"
                    autoComplete="off"
                    required
                    maxLength={500}
                    autoFocus
                    value={reason}
                    onChange={(e) => setReason(e.target.value)}
                    placeholder="Cliente desistiu"
                    hint="Obrigatório, até 500 caracteres."
                  />
                  {error && <Alert>{error}</Alert>}
                  <div className="vendas__actions">
                    <Button type="submit" disabled={pending}>
                      {pending ? 'A anular…' : 'Confirmar anulação'}
                    </Button>
                    <Button variant="ghost" onClick={close} disabled={pending}>
                      Cancelar
                    </Button>
                  </div>
                </form>
              )}
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}
