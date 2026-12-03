package auth

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
	"github.com/VascoDuart/loja-da-quinta/api/internal/users"
)

// Users is what auth needs from the users module (implemented by
// users.Service).
type Users interface {
	Authenticate(ctx context.Context, email, password string) (users.User, error)
	GetActive(ctx context.Context, id uuid.UUID) (users.User, error)
	// AccountID is the id of the account with this e-mail, or uuid.Nil: only
	// for the audit log of a failed login.
	AccountID(ctx context.Context, email string) (uuid.UUID, error)
}

// SessionStore keeps the refresh tokens. Logins, failed logins, logouts and
// reused tokens are recorded in the audit log (ADR-0017).
type SessionStore interface {
	// Create saves the first token of a family (a login).
	Create(ctx context.Context, userID, familyID uuid.UUID, hash []byte, expiresAt time.Time) error

	// FailedLogin records a failed login. accountID is the account of the
	// e-mail typed, or uuid.Nil if there is none; the e-mail itself is never
	// recorded.
	FailedLogin(ctx context.Context, accountID uuid.UUID) error

	// Rotate swaps the token oldHash for newHash, in the same family, in a
	// transaction. It returns ErrSessionInvalid if oldHash does not exist or
	// has expired, and ErrRefreshReused (after revoking the family) if it was
	// already used.
	Rotate(ctx context.Context, oldHash, newHash []byte, now, newExpiresAt time.Time) (userID, familyID uuid.UUID, err error)

	// RevokeFamily revokes every active token of a family.
	RevokeFamily(ctx context.Context, familyID uuid.UUID) error

	// RevokeFamilyOf revokes the family of the token with this hash (a
	// logout). It does nothing if the token does not exist.
	RevokeFamilyOf(ctx context.Context, hash []byte) error
}

// Tokens issues and verifies access tokens.
type Tokens interface {
	Issue(p identity.Principal, now time.Time) (string, error)
	// Verify returns identity.ErrTokenExpired or identity.ErrUnauthenticated.
	Verify(token string, now time.Time) (identity.Principal, error)
}
