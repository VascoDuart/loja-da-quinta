/**
 * Sales report logic that does not need the screen: default ranges, period
 * labels and the CSV export (RF-14).
 */
import type { Payment, ReportGroupBy, SalesReport } from '../../api/generated/model'
import { addDays, centsToInput, formatDate, milliToInput } from '../../shared/lib/format'

export const paymentLabel: Record<Payment, string> = { numerario: 'Numerário', mbway: 'MB Way' }

export const unitColumn: Record<SalesReport['topProducts'][number]['unit'], string> = {
  kg: 'kg',
  l: 'L',
  un: 'unidade',
  molho: 'molho',
  duzia: 'dúzia',
}

/**
 * The range shown when a grouping is chosen, ending today: the last 30 days,
 * the last 12 weeks (from a Monday) or the last 12 months (from a 1st).
 */
export function defaultRange(groupBy: ReportGroupBy, today: string): { from: string; to: string } {
  if (groupBy === 'day') return { from: addDays(today, -29), to: today }
  if (groupBy === 'week') {
    const sinceMonday = (new Date(`${today}T12:00:00Z`).getUTCDay() + 6) % 7
    return { from: addDays(today, -sinceMonday - 11 * 7), to: today }
  }
  const first = new Date(`${today.slice(0, 7)}-01T12:00:00Z`)
  first.setUTCMonth(first.getUTCMonth() - 11)
  return { from: first.toISOString().slice(0, 10), to: today }
}

const month = new Intl.DateTimeFormat('pt-PT', { timeZone: 'UTC', month: 'long', year: 'numeric' })

/** "2026-11-23" → "23/11/2026", "Semana de 23/11/2026" or "novembro de 2026". */
export function periodLabel(start: string, groupBy: ReportGroupBy): string {
  if (groupBy === 'day') return formatDate(start)
  if (groupBy === 'week') return `Semana de ${formatDate(start)}`
  return month.format(new Date(`${start}T12:00:00Z`))
}

/**
 * One CSV cell for a spreadsheet in Portuguese. A text that starts like a
 * formula gets an apostrophe in front, so opening the file never runs it
 * (CSV injection: product names are typed by people).
 */
function cell(value: string): string {
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value
  return /[;"\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe
}

/**
 * Semicolons and decimal commas, as Excel in Portuguese expects, with a byte
 * order mark so that it reads the accents as UTF-8.
 */
function csv(rows: string[][]): string {
  return `\uFEFF${rows.map((r) => r.map(cell).join(';')).join('\r\n')}\r\n`
}

export function periodsCsv(report: SalesReport): string {
  const header = { day: 'Dia', week: 'Semana (segunda-feira)', month: 'Mês' }[report.groupBy]
  return csv([
    [header, 'Vendas', 'Total (EUR)', 'IVA incluído (EUR)'],
    ...report.periods.map((p) => [
      report.groupBy === 'month' ? periodLabel(p.start, 'month') : formatDate(p.start),
      String(p.saleCount),
      centsToInput(p.totalCents),
      centsToInput(p.vatCents),
    ]),
  ])
}

export function productsCsv(report: SalesReport): string {
  return csv([
    ['Produto', 'Quantidade', 'Unidade', 'Total (EUR)'],
    ...report.topProducts.map((p) => [
      p.productName,
      milliToInput(p.quantityMilli),
      unitColumn[p.unit],
      centsToInput(p.totalCents),
    ]),
  ])
}

/** Saves a text as a file, from data already in the browser. */
export function downloadCsv(filename: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}
