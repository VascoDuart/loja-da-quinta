package users

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/auditlog"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/db/sqlcgen"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// PostgresRepo implements Repo with the sqlc queries (queries/users.sql).
// Creating and editing a user is recorded in the audit log, in the same
// transaction; the password (or its hash) never goes there.
type PostgresRepo struct {
	pool  *pgxpool.Pool
	audit auditlog.Recorder
}

// NewPostgresRepo creates the repository.
func NewPostgresRepo(pool *pgxpool.Pool, audit auditlog.Recorder) *PostgresRepo {
	return &PostgresRepo{pool: pool, audit: audit}
}

var _ Repo = (*PostgresRepo)(nil)

func (r *PostgresRepo) q() *sqlcgen.Queries { return sqlcgen.New(r.pool) }

func (r *PostgresRepo) FindByEmail(ctx context.Context, email string) (User, error) {
	row, err := r.q().GetUserByEmail(ctx, email)
	if err != nil {
		return User{}, notFound(err)
	}
	return toUser(row), nil
}

func (r *PostgresRepo) FindByID(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := r.q().GetUserByID(ctx, id)
	if err != nil {
		return User{}, notFound(err)
	}
	return toUser(row), nil
}

func (r *PostgresRepo) List(ctx context.Context) ([]User, error) {
	rows, err := r.q().ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the users: %w", err)
	}
	out := make([]User, len(rows))
	for i, row := range rows {
		out[i] = toUser(row)
	}
	return out, nil
}

func (r *PostgresRepo) Create(ctx context.Context, n NewRecord) (User, error) {
	var u User
	err := r.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		row, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{
			Email:        n.Email,
			Name:         n.Name,
			PasswordHash: n.PasswordHash,
			Role:         string(n.Role),
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
				return ErrEmailTaken
			}
			return fmt.Errorf("create the user: %w", err)
		}
		u = toUser(row)
		return r.audit.Record(ctx, tx, auditlog.Event{
			Action: "user.created", Entity: "user", EntityID: u.ID.String(),
			Metadata: map[string]any{"email": u.Email, "name": u.Name, "role": string(u.Role)},
		})
	})
	return u, err
}

func (r *PostgresRepo) Update(ctx context.Context, id uuid.UUID, c Changes) (User, error) {
	var u User
	err := r.inTx(ctx, func(tx pgx.Tx, q *sqlcgen.Queries) error {
		before, err := q.LockUser(ctx, id)
		if err != nil {
			return notFound(err)
		}
		var role *string
		if c.Role != nil {
			s := string(*c.Role)
			role = &s
		}
		row, err := q.UpdateUser(ctx, sqlcgen.UpdateUserParams{
			ID: id, Name: c.Name, Role: role, Active: c.Active, PasswordHash: c.PasswordHash,
		})
		if err != nil {
			return notFound(err)
		}
		u = toUser(row)
		changes := auditlog.Changes{}
		auditlog.Field(changes, "name", before.Name, row.Name)
		auditlog.Field(changes, "role", before.Role, row.Role)
		auditlog.Field(changes, "active", before.Active, row.Active)
		return r.audit.Record(ctx, tx, auditlog.Event{
			Action: "user.updated", Entity: "user", EntityID: id.String(),
			Metadata: map[string]any{
				"email": row.Email, "changes": changes, "passwordChanged": c.PasswordHash != nil,
			},
		})
	})
	return u, err
}

// inTx runs fn in a transaction: commits if fn succeeds, rolls back if not.
func (r *PostgresRepo) inTx(ctx context.Context, fn func(tx pgx.Tx, q *sqlcgen.Queries) error) error {
	tx, err := r.pool.Begin(ctx)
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

func toUser(row sqlcgen.User) User {
	return User{
		ID: row.ID, Email: row.Email, Name: row.Name, PasswordHash: row.PasswordHash,
		Role: identity.Role(row.Role), Active: row.Active, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("read the user: %w", err)
}
