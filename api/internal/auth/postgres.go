package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/auditlog"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/db/sqlcgen"
)

// PostgresStore implements SessionStore with the sqlc queries
// (queries/auth.sql). The audit events go in the same transaction as the
// change to the tokens. They never carry a token, a hash or a password.
type PostgresStore struct {
	pool  *pgxpool.Pool
	audit auditlog.Recorder
}

// NewPostgresStore creates the store.
func NewPostgresStore(pool *pgxpool.Pool, audit auditlog.Recorder) *PostgresStore {
	return &PostgresStore{pool: pool, audit: audit}
}

var _ SessionStore = (*PostgresStore)(nil)

func (s *PostgresStore) Create(ctx context.Context, userID, familyID uuid.UUID, hash []byte, expiresAt time.Time) error {
	return s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		if err := q.InsertRefreshToken(ctx, sqlcgen.InsertRefreshTokenParams{
			UserID: userID, TokenHash: hash, FamilyID: familyID, ExpiresAt: expiresAt,
		}); err != nil {
			return fmt.Errorf("save the refresh token: %w", err)
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "session.login", Entity: "session", EntityID: userID.String(), ActorID: userID,
		})
	})
}

func (s *PostgresStore) FailedLogin(ctx context.Context, accountID uuid.UUID) error {
	return s.inTx(ctx, func(tx pgx.Tx, _ *sqlcgen.Queries) error {
		e := auditlog.Event{Action: "session.login_failed", Entity: "session"}
		if accountID != uuid.Nil {
			e.EntityID = accountID.String()
		}
		return s.audit.Record(ctx, tx, e)
	})
}

// Rotate runs in a transaction with the token's row locked (FOR UPDATE): if
// two requests arrive with the same token, the second waits and then sees it
// revoked, so it counts as a reuse.
func (s *PostgresStore) Rotate(ctx context.Context, oldHash, newHash []byte, now, newExpiresAt time.Time) (userID, familyID uuid.UUID, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	q := sqlcgen.New(tx)

	row, err := q.GetRefreshTokenForUpdate(ctx, oldHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, uuid.Nil, ErrSessionInvalid
	}
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("read the refresh token: %w", err)
	}

	if row.RevokedAt != nil {
		if _, err := q.RevokeRefreshFamily(ctx, row.FamilyID); err != nil {
			return uuid.Nil, uuid.Nil, fmt.Errorf("revoke the family: %w", err)
		}
		if err := s.audit.Record(ctx, tx, auditlog.Event{
			Action: "session.refresh_reused", Entity: "session", EntityID: row.UserID.String(), ActorID: row.UserID,
		}); err != nil {
			return uuid.Nil, uuid.Nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return uuid.Nil, uuid.Nil, fmt.Errorf("revoke the family: %w", err)
		}
		return row.UserID, row.FamilyID, ErrRefreshReused
	}
	if !now.Before(row.ExpiresAt) {
		return uuid.Nil, uuid.Nil, ErrSessionInvalid
	}

	if err := q.RevokeRefreshToken(ctx, row.ID); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("revoke the refresh token: %w", err)
	}
	if err := q.InsertRefreshToken(ctx, sqlcgen.InsertRefreshTokenParams{
		UserID: row.UserID, TokenHash: newHash, FamilyID: row.FamilyID, ExpiresAt: newExpiresAt,
	}); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("save the new refresh token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("rotate the refresh token: %w", err)
	}
	return row.UserID, row.FamilyID, nil
}

func (s *PostgresStore) RevokeFamily(ctx context.Context, familyID uuid.UUID) error {
	_, err := sqlcgen.New(s.pool).RevokeRefreshFamily(ctx, familyID)
	return err
}

// RevokeFamilyOf is the logout. It is recorded only when it ends a session
// (a token already revoked changes nothing).
func (s *PostgresStore) RevokeFamilyOf(ctx context.Context, hash []byte) error {
	return s.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		row, err := q.GetRefreshFamilyByHash(ctx, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the refresh token: %w", err)
		}
		n, err := q.RevokeRefreshFamily(ctx, row.FamilyID)
		if err != nil {
			return fmt.Errorf("revoke the family: %w", err)
		}
		if n == 0 {
			return nil
		}
		return s.audit.Record(ctx, tx, auditlog.Event{
			Action: "session.logout", Entity: "session", EntityID: row.UserID.String(), ActorID: row.UserID,
		})
	})
}

// RevokeAllForUser ends every session of a user. It implements
// users.SessionRevoker: the users module calls it when deactivating a user or
// changing their role or password (that edit is the audit event).
func (s *PostgresStore) RevokeAllForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := sqlcgen.New(s.pool).RevokeUserRefreshTokens(ctx, userID)
	return err
}

// inTx runs fn in a transaction: commits if fn succeeds, rolls back if not.
func (s *PostgresStore) inTx(ctx context.Context, fn func(tx pgx.Tx, q *sqlcgen.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after Commit
	if err := fn(tx, sqlcgen.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit the transaction: %w", err)
	}
	return nil
}
