-- Queries of the audit module. Only this module reads audit_log; the other
-- modules write to it through the audit Recorder, inside their own
-- transactions (ADR-0017).

-- The IP goes in as text ('' = none) so that an invalid value fails here, in
-- the transaction of the change, and never silently.
-- name: InsertAuditEvent :exec
INSERT INTO audit_log (actor_id, action, entity, entity_id, ip, metadata)
VALUES (sqlc.narg(actor_id), sqlc.arg(action), sqlc.arg(entity), sqlc.narg(entity_id),
        NULLIF(sqlc.arg(ip)::text, '')::inet, sqlc.arg(metadata)::jsonb);

-- The newest events first, with optional filters, one page at a time
-- (keyset: the page after the last id seen).
-- name: ListAuditEvents :many
SELECT id, created_at, actor_id, action, entity, entity_id, coalesce(host(ip), '')::text AS ip, metadata
FROM audit_log
WHERE created_at >= sqlc.arg(from_time) AND created_at < sqlc.arg(to_time)
  AND (sqlc.narg(actor_id)::uuid IS NULL OR actor_id = sqlc.narg(actor_id))
  AND (sqlc.narg(entity)::text IS NULL OR entity = sqlc.narg(entity))
  AND (sqlc.narg(entity_id)::text IS NULL OR entity_id = sqlc.narg(entity_id))
  AND (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id))
ORDER BY id DESC
LIMIT sqlc.arg(max_rows);
