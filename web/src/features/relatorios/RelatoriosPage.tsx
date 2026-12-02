import { useState } from 'react'

import { useGetSalesReport } from '../../api/generated/endpoints/reports/reports'
import type { ReportGroupBy, SalesReport } from '../../api/generated/model'
import { errorMessage } from '../../api/http'
import { formatEuro, formatQuantity, lisbonToday } from '../../shared/lib/format'
import { Alert, Button, RadioGroup, TextField } from '../../shared/ui/ui'
import { defaultRange, downloadCsv, paymentLabel, periodLabel, periodsCsv, productsCsv } from './report'
import './RelatoriosPage.css'

const groupings = [
  { value: 'day', label: 'Dia' },
  { value: 'week', label: 'Semana' },
  { value: 'month', label: 'Mês' },
] as const

const perPeriod: Record<ReportGroupBy, string> = { day: 'dia', week: 'semana', month: 'mês' }

const salesCount = (n: number) => `${n} ${n === 1 ? 'venda' : 'vendas'}`

/**
 * Relatórios de vendas (UC-08), só para o gestor: totais, vendas por dia,
 * semana ou mês, pagamentos e produtos que mais venderam, com exportação CSV.
 * As vendas anuladas não contam e os dias são os de Lisboa (a API soma tudo).
 */
export default function RelatoriosPage() {
  const [today] = useState(lisbonToday)
  const [groupBy, setGroupBy] = useState<ReportGroupBy>('day')
  const [range, setRange] = useState(() => defaultRange('day', today))
  const backwards = range.from > range.to
  const query = useGetSalesReport({ ...range, groupBy }, { query: { enabled: !backwards } })
  const report = !backwards && query.data?.status === 200 ? query.data.data : undefined

  function choose(next: ReportGroupBy) {
    setGroupBy(next)
    setRange(defaultRange(next, today))
  }

  const setDay = (end: 'from' | 'to') => (value: string) => {
    if (value) setRange((r) => ({ ...r, [end]: value }))
  }

  return (
    <div className="reports">
      <section className="reports__card" aria-labelledby="reports-range">
        <h2 id="reports-range" className="reports__title">
          Intervalo
        </h2>
        <RadioGroup legend="Agrupar por" name="groupBy" value={groupBy} options={groupings} onChange={choose} />
        <div className="reports__range">
          <TextField
            label="De"
            type="date"
            name="from"
            max={today}
            value={range.from}
            onChange={(e) => setDay('from')(e.target.value)}
          />
          <TextField
            label="Até"
            type="date"
            name="to"
            max={today}
            value={range.to}
            onChange={(e) => setDay('to')(e.target.value)}
          />
        </div>
        <p className="reports__muted">As vendas anuladas não contam. Os dias são os de Lisboa.</p>
        {backwards && <Alert>O dia inicial tem de ser anterior ou igual ao dia final.</Alert>}
        {!backwards && query.isPending && <p role="status">A carregar o relatório…</p>}
        {!backwards && query.isError && <Alert>{errorMessage(query.error)}</Alert>}
      </section>

      {report && <Report report={report} />}
    </div>
  )
}

function Report({ report }: { report: SalesReport }) {
  const { totals, groupBy, from, to } = report
  const file = (what: string) => `${what}_${from}_${to}.csv`
  const largestPayment = Math.max(...report.payments.map((p) => p.totalCents))
  const largestProduct = report.topProducts[0]?.totalCents ?? 0

  return (
    <>
      <dl className="reports__tiles">
        <Tile label="Total vendido" value={formatEuro(totals.totalCents)} />
        <Tile label="Vendas" value={String(totals.saleCount)} testId="relatorio-vendas" />
        <Tile label="IVA incluído" value={formatEuro(totals.vatCents)} />
      </dl>

      {totals.saleCount === 0 ? (
        <p className="reports__muted">Não há vendas neste intervalo.</p>
      ) : (
        <>
          <section className="reports__card" aria-labelledby="reports-periods">
            <h2 id="reports-periods" className="reports__title">
              Vendas por {perPeriod[groupBy]}
            </h2>
            {/* Um relatório novo começa sem nenhuma barra escolhida. */}
            <PeriodChart key={`${groupBy}-${from}-${to}`} report={report} />
            <details className="reports__details">
              <summary>Ver os valores em tabela</summary>
              <table className="reports__table">
                <thead>
                  <tr>
                    <th scope="col">Período</th>
                    <th scope="col">Vendas</th>
                    <th scope="col">Total</th>
                    <th scope="col">IVA</th>
                  </tr>
                </thead>
                <tbody>
                  {report.periods.map((p) => (
                    <tr key={p.start}>
                      <th scope="row">{periodLabel(p.start, groupBy)}</th>
                      <td>{p.saleCount}</td>
                      <td>{formatEuro(p.totalCents)}</td>
                      <td>{formatEuro(p.vatCents)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </details>
            <Button
              variant="secondary"
              onClick={() => downloadCsv(file(`vendas-por-${perPeriodFile[groupBy]}`), periodsCsv(report))}
            >
              Exportar períodos (CSV)
            </Button>
          </section>

          <section className="reports__card" aria-labelledby="reports-payments">
            <h2 id="reports-payments" className="reports__title">
              Por método de pagamento
            </h2>
            <ul className="reports__ranking" aria-label="Totais por método de pagamento">
              {report.payments.map((p) => (
                <Row
                  key={p.payment}
                  name={paymentLabel[p.payment]}
                  detail={salesCount(p.saleCount)}
                  cents={p.totalCents}
                  largest={largestPayment}
                />
              ))}
            </ul>
          </section>

          <section className="reports__card" aria-labelledby="reports-products">
            <h2 id="reports-products" className="reports__title">
              Produtos que mais venderam
            </h2>
            <p className="reports__muted">Os 10 primeiros, pelo valor vendido.</p>
            <ol className="reports__ranking" aria-label="Produtos que mais venderam">
              {report.topProducts.map((p) => (
                <Row
                  key={p.productId}
                  name={p.productName}
                  detail={formatQuantity(p.quantityMilli / 1000, p.unit)}
                  cents={p.totalCents}
                  largest={largestProduct}
                />
              ))}
            </ol>
            <Button
              variant="secondary"
              onClick={() => downloadCsv(file('produtos-mais-vendidos'), productsCsv(report))}
            >
              Exportar produtos (CSV)
            </Button>
          </section>
        </>
      )}
    </>
  )
}

const perPeriodFile: Record<ReportGroupBy, string> = { day: 'dia', week: 'semana', month: 'mes' }

function Tile({ label, value, testId }: { label: string; value: string; testId?: string }) {
  return (
    <div className="reports__tile">
      <dt>{label}</dt>
      <dd data-testid={testId}>{value}</dd>
    </div>
  )
}

/**
 * Barras do total de cada período, numa só cor (uma série, uma grandeza).
 * Passar ou tocar numa barra mostra o valor por cima; o gráfico é só visual,
 * os leitores de ecrã e o teclado têm a tabela com os mesmos números.
 */
function PeriodChart({ report }: { report: SalesReport }) {
  const { periods, groupBy } = report
  const [active, setActive] = useState<number | null>(null)
  const largest = Math.max(...periods.map((p) => p.totalCents))
  const shown = active === null ? undefined : periods[active]
  const first = periods[0]
  const last = periods.at(-1)

  return (
    <div className="chart" aria-hidden="true" onPointerLeave={() => setActive(null)}>
      <p className="chart__readout">
        {shown
          ? `${periodLabel(shown.start, groupBy)}: ${formatEuro(shown.totalCents)} · ${salesCount(shown.saleCount)}`
          : `Máximo: ${formatEuro(largest)}`}
      </p>
      {/* Com muitas barras, o espaço entre elas comia-as. */}
      <div className={periods.length > 90 ? 'chart__plot chart__plot--dense' : 'chart__plot'}>
        {periods.map((p, i) => (
          <div
            key={p.start}
            className={i === active ? 'chart__slot chart__slot--active' : 'chart__slot'}
            onPointerEnter={() => setActive(i)}
            onClick={() => setActive(i)}
          >
            {p.totalCents > 0 && (
              <div className="chart__bar" style={{ height: `${(100 * p.totalCents) / largest}%` }} />
            )}
          </div>
        ))}
      </div>
      <div className="chart__axis">
        <span>{first && periodLabel(first.start, groupBy)}</span>
        {periods.length > 1 && <span>{last && periodLabel(last.start, groupBy)}</span>}
      </div>
    </div>
  )
}

/** Uma linha de uma lista ordenada por valor, com uma barra proporcional. */
function Row({ name, detail, cents, largest }: { name: string; detail: string; cents: number; largest: number }) {
  return (
    <li className="reports__row">
      <span className="reports__name">{name}</span>
      <span className="reports__muted">{detail}</span>
      <strong className="reports__value">{formatEuro(cents)}</strong>
      <span className="reports__track" aria-hidden="true">
        <span className="reports__fill" style={{ width: largest ? `${(100 * cents) / largest}%` : 0 }} />
      </span>
    </li>
  )
}
