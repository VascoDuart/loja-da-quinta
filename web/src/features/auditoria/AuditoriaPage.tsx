import { useState } from 'react'

import { listAuditEvents, useListAuditEvents } from '../../api/generated/endpoints/audit/audit'
import { useListUsers } from '../../api/generated/endpoints/users/users'
import type { AuditEntity, AuditEvent, ListAuditEventsParams } from '../../api/generated/model'
import { errorMessage } from '../../api/http'
import { addDays, formatDateTime, lisbonToday } from '../../shared/lib/format'
import { Alert, Button, SelectField, TextField } from '../../shared/ui/ui'
import { actionLabel, describe, entityLabel } from './audit'
import './AuditoriaPage.css'

const PAGE = 50

const entities = [
  { value: '', label: 'Todas' },
  ...Object.entries(entityLabel).map(([value, label]) => ({ value, label })),
]

/**
 * Audit log (UC-11, RF-17), only for the manager: who did what, when and
 * from which IP, filtered by user, kind of record and period (days in
 * Lisbon). The API sends a page at a time; "Carregar mais" asks for the next
 * one. The IP disappears after 90 days (RNF-13).
 */
export default function AuditoriaPage() {
  const [today] = useState(lisbonToday)
  const [filters, setFilters] = useState({ actorId: '', entity: '', from: addDays(today, -6), to: today })
  const backwards = filters.from > filters.to
  const params: ListAuditEventsParams = {
    from: filters.from,
    to: filters.to,
    limit: PAGE,
    ...(filters.actorId && { actorId: filters.actorId }),
    ...(filters.entity && { entity: filters.entity as AuditEntity }),
  }
  const first = useListAuditEvents(params, { query: { enabled: !backwards } })
  const firstPage = !backwards && first.data?.status === 200 ? first.data.data : undefined

  // The pages after the first, for the current filters only.
  const [more, setMore] = useState<{ key: string; items: AuditEvent[]; next?: number | undefined }>()
  const [loadingMore, setLoadingMore] = useState(false)
  const [moreError, setMoreError] = useState<string | null>(null)
  const key = JSON.stringify(params)
  const extra = more?.key === key ? more : undefined
  const events = [...(firstPage?.items ?? []), ...(extra?.items ?? [])]
  const next = extra ? extra.next : firstPage?.nextBefore

  const users = useListUsers()
  const people = users.data?.status === 200 ? users.data.data : []
  const nameOf = new Map(people.map((u) => [u.id, u.name]))

  function set(field: keyof typeof filters) {
    return (value: string) => {
      setMoreError(null)
      if ((field === 'from' || field === 'to') && !value) return
      setFilters((f) => ({ ...f, [field]: value }))
    }
  }

  async function loadMore() {
    if (!next || loadingMore) return
    setLoadingMore(true)
    setMoreError(null)
    try {
      const res = await listAuditEvents({ ...params, before: next })
      if (res.status === 200) {
        setMore({ key, items: [...(extra?.items ?? []), ...res.data.items], next: res.data.nextBefore })
      }
    } catch (err) {
      setMoreError(errorMessage(err))
    } finally {
      setLoadingMore(false)
    }
  }

  function who(e: AuditEvent): string {
    if (!e.actorId) return e.action === 'session.login_failed' ? 'Desconhecido' : 'Sistema'
    return nameOf.get(e.actorId) ?? 'Utilizador removido'
  }

  return (
    <div className="auditoria">
      <section className="auditoria__card" aria-labelledby="auditoria-filtros">
        <h2 id="auditoria-filtros" className="auditoria__title">
          Pesquisar
        </h2>
        <div className="auditoria__filters">
          <SelectField
            label="Utilizador"
            name="actorId"
            value={filters.actorId}
            onChange={(e) => set('actorId')(e.target.value)}
            options={[{ value: '', label: 'Todos' }, ...people.map((u) => ({ value: u.id, label: u.name }))]}
          />
          <SelectField
            label="Entidade"
            name="entity"
            value={filters.entity}
            onChange={(e) => set('entity')(e.target.value)}
            options={entities}
          />
          <TextField
            label="De"
            type="date"
            name="from"
            max={today}
            value={filters.from}
            onChange={(e) => set('from')(e.target.value)}
          />
          <TextField
            label="Até"
            type="date"
            name="to"
            max={today}
            value={filters.to}
            onChange={(e) => set('to')(e.target.value)}
          />
        </div>
        {backwards && <Alert>A data de início tem de ser anterior ou igual à data de fim.</Alert>}
      </section>

      <section className="auditoria__card" aria-labelledby="auditoria-eventos">
        <h2 id="auditoria-eventos" className="auditoria__title">
          Eventos
        </h2>
        {first.isPending && !backwards && <p role="status">A carregar os eventos…</p>}
        {first.isError && <Alert>{errorMessage(first.error)}</Alert>}
        {firstPage && events.length === 0 && <p className="auditoria__muted">Não há eventos com estes filtros.</p>}

        <ol className="auditoria__list" aria-label="Eventos">
          {events.map((e) => {
            const details = describe(e)
            return (
              <li key={e.id} className="auditoria__event">
                <div className="auditoria__head">
                  <strong>{actionLabel[e.action]}</strong>
                  <span>{who(e)}</span>
                  <time className="auditoria__muted" dateTime={e.createdAt}>
                    {formatDateTime(e.createdAt)}
                  </time>
                </div>
                <p className="auditoria__muted">
                  {entityLabel[e.entity]}
                  {e.entityId && ` · ${e.entityId}`}
                  {' · '}
                  {e.ip ? `IP ${e.ip}` : 'Sem IP'}
                </p>
                {details.length > 0 && (
                  <ul className="auditoria__details">
                    {details.map((d) => (
                      <li key={d}>{d}</li>
                    ))}
                  </ul>
                )}
              </li>
            )
          })}
        </ol>
        {moreError && <Alert>{moreError}</Alert>}
        {next && (
          <Button variant="secondary" onClick={() => void loadMore()} disabled={loadingMore}>
            {loadingMore ? 'A carregar…' : 'Carregar mais'}
          </Button>
        )}
      </section>
    </div>
  )
}
