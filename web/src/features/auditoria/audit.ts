import type { AuditAction, AuditEntity, AuditEvent, Unit } from '../../api/generated/model'
import { formatDate, formatEuro, formatQuantity, formatSeason, milliToInput } from '../../shared/lib/format'

/** What each action means, for the person reading the audit log. */
export const actionLabel: Record<AuditAction, string> = {
  'session.login': 'Início de sessão',
  'session.login_failed': 'Início de sessão falhado',
  'session.logout': 'Fim de sessão',
  'session.refresh_reused': 'Sessão revogada (token reutilizado)',
  'user.created': 'Utilizador criado',
  'user.updated': 'Utilizador alterado',
  'category.created': 'Categoria criada',
  'category.renamed': 'Categoria renomeada',
  'category.deleted': 'Categoria apagada',
  'product.created': 'Produto criado',
  'product.updated': 'Produto alterado',
  'product.deleted': 'Produto apagado',
  'product_image.replaced': 'Imagem do produto trocada',
  'product_image.deleted': 'Imagem do produto apagada',
  'stock_lot.created': 'Entrada de stock',
  'stock_lot.adjusted': 'Ajuste de stock',
  'sale.created': 'Venda registada',
  'sale.voided': 'Venda anulada',
  'audit_log.ips_cleared': 'IPs antigos apagados',
}

/** The kinds of record, in the order of the filter. */
export const entityLabel: Record<AuditEntity, string> = {
  session: 'Sessões',
  user: 'Utilizadores',
  category: 'Categorias',
  product: 'Produtos',
  product_image: 'Imagens dos produtos',
  stock_lot: 'Lotes de stock',
  sale: 'Vendas',
  audit_log: 'Auditoria',
}

const fieldLabel: Record<string, string> = {
  name: 'Nome',
  email: 'E-mail',
  role: 'Papel',
  active: 'Ativo',
  category: 'Categoria',
  unit: 'Unidade',
  priceCents: 'Preço',
  vatRate: 'IVA',
  seasonMonths: 'Época',
  lowStockMilli: 'Stock baixo',
  isPublic: 'No catálogo público',
  number: 'Venda',
  payment: 'Pagamento',
  totalCents: 'Total',
  lines: 'Linhas',
  reason: 'Motivo',
  type: 'Tipo',
  harvestedOn: 'Colheita',
  expiresOn: 'Validade',
  rows: 'Linhas sem IP',
}

const valueLabel: Record<string, string> = {
  gestor: 'Gestor',
  funcionario: 'Funcionário',
  numerario: 'Numerário',
  mbway: 'MB Way',
  ajuste: 'Ajuste',
  quebra: 'Quebra',
}

/** A value of the metadata as text, by the field it belongs to. */
export function formatValue(field: string, value: unknown): string {
  if (value === null || value === undefined || value === '') return '—'
  if (typeof value === 'boolean') return value ? 'Sim' : 'Não'
  if (typeof value === 'number') {
    if (field.endsWith('Cents')) return formatEuro(value)
    if (field.endsWith('Milli')) return milliToInput(value)
    if (field === 'vatRate') return `${value}%`
  }
  if (field === 'seasonMonths' && Array.isArray(value)) return formatSeason(value as number[])
  if (field.endsWith('On') && typeof value === 'string') return formatDate(value)
  if (typeof value === 'string') return valueLabel[value] ?? value
  return JSON.stringify(value)
}

type Change = { from?: unknown; to?: unknown }

/**
 * The details of an event, one line each: what changed in an edit (before →
 * after) and the known fields of the metadata. Ids are left out: the event
 * already says which record it is.
 */
export function describe(e: AuditEvent): string[] {
  const m = e.metadata
  const lines: string[] = []
  const changes = (m.changes ?? {}) as Record<string, Change>
  for (const [field, c] of Object.entries(changes)) {
    lines.push(`${fieldLabel[field] ?? field}: ${formatValue(field, c.from)} → ${formatValue(field, c.to)}`)
  }
  if (typeof m.quantityMilli === 'number' && typeof m.unit === 'string') {
    lines.push(`Quantidade: ${formatQuantity(m.quantityMilli / 1000, m.unit as Unit)}`)
  }
  const left = m.leftMilli as Change | undefined
  if (left && typeof left.from === 'number' && typeof left.to === 'number' && typeof m.unit === 'string') {
    const unit = m.unit as Unit
    lines.push(`No lote: ${formatQuantity(left.from / 1000, unit)} → ${formatQuantity(left.to / 1000, unit)}`)
  }
  for (const [field, value] of Object.entries(m)) {
    if (field === 'changes' || !(field in fieldLabel)) continue
    if (field === 'unit' && typeof m.quantityMilli === 'number') continue
    lines.push(`${fieldLabel[field]}: ${formatValue(field, value)}`)
  }
  if (m.passwordChanged === true) lines.push('Palavra-passe alterada')
  return lines
}
