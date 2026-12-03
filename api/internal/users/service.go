package users

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// Service has the use cases of the users.
//
// The management methods receive who asks (actor) and check the role again:
// the API's RBAC already did, but if another module or a bug calls the
// service by another path, the rule still holds.
type Service struct {
	repo     Repo
	hasher   Hasher
	sessions SessionRevoker
	// dummyHash makes an unknown e-mail take as long as a wrong password:
	// without it, the response time would reveal which accounts exist.
	dummyHash string
}

// NewService creates the service and computes the reference hash. sessions
// may be nil only in commands that never edit users (createuser).
func NewService(ctx context.Context, repo Repo, hasher Hasher, sessions SessionRevoker) (*Service, error) {
	dummy, err := hasher.Hash(ctx, "palavra-passe-que-nunca-coincide")
	if err != nil {
		return nil, fmt.Errorf("compute the reference hash: %w", err)
	}
	return &Service{repo: repo, hasher: hasher, sessions: sessions, dummyHash: dummy}, nil
}

// Authenticate checks the e-mail and the password. It always returns
// ErrInvalidCredentials when it fails, whatever the reason.
func (s *Service) Authenticate(ctx context.Context, email, password string) (User, error) {
	u, err := s.repo.FindByEmail(ctx, NormalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		_, _ = s.hasher.Verify(ctx, password, s.dummyHash)
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, err
	}
	ok, err := s.hasher.Verify(ctx, password, u.PasswordHash)
	if err != nil {
		return User{}, fmt.Errorf("verify the password: %w", err)
	}
	// A deactivated account is only checked after the hash, to take as long.
	if !ok || !u.Active {
		return User{}, ErrInvalidCredentials
	}
	return u, nil
}

// AccountID returns the id of the account with this e-mail, or uuid.Nil if
// there is none. Only for the audit log of a failed login (the e-mail typed
// is never recorded: it may be a password typed in the wrong field); never
// for a response, which would reveal which accounts exist.
func (s *Service) AccountID(ctx context.Context, email string) (uuid.UUID, error) {
	u, err := s.repo.FindByEmail(ctx, NormalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, err
	}
	return u.ID, nil
}

// GetActive returns an active user, or ErrNotFound.
func (s *Service) GetActive(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return User{}, err
	}
	if !u.Active {
		return User{}, ErrNotFound
	}
	return u, nil
}

// ActiveManagerEmails returns the e-mails of the active managers, for the
// shop's notices (stock alerts). It does not receive who asks: it only serves
// other modules, never a user's request.
func (s *Service) ActiveManagerEmails(ctx context.Context) ([]string, error) {
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, u := range all {
		if u.Active && u.Role == identity.RoleGestor {
			out = append(out, u.Email)
		}
	}
	return out, nil
}

// Create creates a user without checking who asks: only for the createuser
// command, which runs with direct access to the database.
func (s *Service) Create(ctx context.Context, n NewUser) (User, error) {
	n.Email = NormalizeEmail(n.Email)
	n.Name = strings.TrimSpace(n.Name)
	if err := n.Validate(); err != nil {
		return User{}, err
	}
	hash, err := s.hasher.Hash(ctx, n.Password)
	if err != nil {
		return User{}, fmt.Errorf("compute the hash: %w", err)
	}
	return s.repo.Create(ctx, NewRecord{Email: n.Email, Name: n.Name, Role: n.Role, PasswordHash: hash})
}

// List returns every user (only the manager).
func (s *Service) List(ctx context.Context, actor identity.Principal) ([]User, error) {
	if err := requireGestor(actor); err != nil {
		return nil, err
	}
	return s.repo.List(ctx)
}

// CreateBy creates a user at a manager's request.
func (s *Service) CreateBy(ctx context.Context, actor identity.Principal, n NewUser) (User, error) {
	if err := requireGestor(actor); err != nil {
		return User{}, err
	}
	return s.Create(ctx, n)
}

// Update edits a user at a manager's request. Deactivating, changing the role
// or the password ends the user's sessions.
func (s *Service) Update(ctx context.Context, actor identity.Principal, id uuid.UUID, u Update) (User, error) {
	if err := requireGestor(actor); err != nil {
		return User{}, err
	}
	if u.Name != nil {
		name := strings.TrimSpace(*u.Name)
		u.Name = &name
	}
	if err := u.Validate(); err != nil {
		return User{}, err
	}
	if id == actor.UserID && ((u.Active != nil && !*u.Active) || (u.Role != nil && *u.Role != identity.RoleGestor)) {
		return User{}, ErrSelfLockout
	}

	before, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return User{}, err
	}
	changes := Changes{Name: u.Name, Role: u.Role, Active: u.Active}
	if u.Password != nil {
		hash, err := s.hasher.Hash(ctx, *u.Password)
		if err != nil {
			return User{}, fmt.Errorf("compute the hash: %w", err)
		}
		changes.PasswordHash = &hash
	}

	after, err := s.repo.Update(ctx, id, changes)
	if err != nil {
		return User{}, err
	}
	// After saving: if revoking fails, refreshing already refuses deactivated
	// accounts, and the error reaches the manager to try again.
	if u.EndsSessions(before) {
		if err := s.sessions.RevokeAllForUser(ctx, id); err != nil {
			return User{}, fmt.Errorf("end the sessions: %w", err)
		}
	}
	return after, nil
}

func requireGestor(actor identity.Principal) error {
	if actor.Role != identity.RoleGestor {
		return identity.ErrForbidden
	}
	return nil
}
