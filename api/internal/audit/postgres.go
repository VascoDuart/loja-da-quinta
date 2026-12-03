package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/auditlog"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/db/sqlcgen"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/httpx"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// PostgresStore is the only code that touches audit_log (queries/audit.sql).
// It records the events of every module, in their transactions, and reads
// them for the search.
type PostgresStore struct{ pool *pgxpool.Pool }

// NewPostgresStore creates the store.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

var (
	_ Repo              = (*PostgresStore)(nil)
	_ auditlog.Recorder = (*PostgresStore)(nil)
)

// Record inserts the event in tx. The author is e.ActorID or, without it,
// the user of the session; the IP is the client's, from the request.
func (s *PostgresStore) Record(ctx context.Context, tx pgx.Tx, e auditlog.Event) error {
	actor := e.ActorID
	if actor == uuid.Nil {
		if p, ok := identity.From(ctx); ok {
			actor = p.UserID
		}
	}
	meta := e.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encode the audit metadata: %w", err)
	}
	var entityID *string
	if e.EntityID != "" {
		entityID = &e.EntityID
	}
	err = sqlcgen.New(tx).InsertAuditEvent(ctx, sqlcgen.InsertAuditEventParams{
		ActorID: pgtype.UUID{Bytes: actor, Valid: actor != uuid.Nil},
		Action:  e.Action, Entity: e.Entity, EntityID: entityID,
		Ip: clientIP(ctx), Metadata: raw,
	})
	if err != nil {
		return fmt.Errorf("record the audit event %s: %w", e.Action, err)
	}
	return nil
}

// clientIP is the request's client IP, or "" when there is none (the
// command line) or it is not an IP address.
func clientIP(ctx context.Context) string {
	ip, err := netip.ParseAddr(httpx.ClientIP(ctx))
	if err != nil {
		return ""
	}
	return ip.Unmap().String()
}

func (s *PostgresStore) List(ctx context.Context, w Window) ([]Event, error) {
	p := sqlcgen.ListAuditEventsParams{
		FromTime: w.FromTime, ToTime: w.ToTime,
		ActorID: pgtype.UUID{Bytes: w.ActorID, Valid: w.ActorID != uuid.Nil},
		MaxRows: int32(w.Limit + 1), //nolint:gosec // at most MaxLimit+1
	}
	if w.Entity != "" {
		p.Entity = &w.Entity
	}
	if w.EntityID != "" {
		p.EntityID = &w.EntityID
	}
	if w.Before > 0 {
		p.BeforeID = &w.Before
	}
	rows, err := sqlcgen.New(s.pool).ListAuditEvents(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("list the audit events: %w", err)
	}
	out := make([]Event, len(rows))
	for i, r := range rows {
		e := Event{ID: r.ID, CreatedAt: r.CreatedAt, Action: r.Action, Entity: r.Entity, IP: r.Ip}
		if r.ActorID.Valid {
			e.ActorID = r.ActorID.Bytes
		}
		if r.EntityID != nil {
			e.EntityID = *r.EntityID
		}
		if err := json.Unmarshal(r.Metadata, &e.Metadata); err != nil {
			return nil, fmt.Errorf("decode the audit metadata of %d: %w", r.ID, err)
		}
		out[i] = e
	}
	return out, nil
}

// ClearOldIPs calls audit_clear_old_ips (migration 00008): the app role has
// no UPDATE on audit_log, only EXECUTE on that function, which runs as the
// owner and only clears the IP of rows older than 90 days.
func (s *PostgresStore) ClearOldIPs(ctx context.Context) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	var n int64
	if err := tx.QueryRow(ctx, "SELECT audit_clear_old_ips()").Scan(&n); err != nil {
		return 0, fmt.Errorf("clear the old audit IPs: %w", err)
	}
	if n > 0 {
		if err := s.Record(ctx, tx, auditlog.Event{
			Action: "audit_log.ips_cleared", Entity: "audit_log", Metadata: map[string]any{"rows": n},
		}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit the transaction: %w", err)
	}
	return n, nil
}
