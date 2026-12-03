package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/ratelimit"
	"github.com/VascoDuart/loja-da-quinta/api/internal/users"
)

// Limits of failed logins (docs/security/controls.md). Only failures count:
// whoever gets the password right is never blocked by someone sharing the
// same IP. The account key is the normalized e-mail, whether it exists or
// not, so that the block does not reveal which accounts exist.
const (
	failuresPerAccount = 5
	accountWindow      = 15 * time.Minute
	failuresPerIP      = 20
	ipWindow           = time.Minute
)

// Service has the use cases of the session.
type Service struct {
	users  Users
	store  SessionStore
	tokens Tokens
	log    *slog.Logger
	now    func() time.Time

	accountFailures *ratelimit.Keyed
	ipFailures      *ratelimit.Keyed
}

// NewService creates the service.
func NewService(u Users, store SessionStore, tokens Tokens, log *slog.Logger) *Service {
	return &Service{
		users:           u,
		store:           store,
		tokens:          tokens,
		log:             log,
		now:             time.Now,
		accountFailures: ratelimit.New(rate.Every(accountWindow/failuresPerAccount), failuresPerAccount, accountWindow),
		ipFailures:      ratelimit.New(rate.Every(ipWindow/failuresPerIP), failuresPerIP, 15*time.Minute),
	}
}

// Login checks the credentials and opens a new session (a new family of
// refresh tokens). A failed login goes to the audit log, with the IP and the
// account of the e-mail if it exists; a login blocked by the limits does
// not (only to the log), so that a flood of attempts cannot fill the audit
// log.
func (s *Service) Login(ctx context.Context, email, password, ip string) (Session, error) {
	account := users.NormalizeEmail(email)
	if s.accountFailures.Exhausted(account) || s.ipFailures.Exhausted(ip) {
		s.log.WarnContext(ctx, "login refused: too many failed attempts", "ip", ip)
		return Session{}, ErrTooManyAttempts
	}

	u, err := s.users.Authenticate(ctx, email, password)
	if errors.Is(err, users.ErrInvalidCredentials) {
		s.accountFailures.Allow(account)
		s.ipFailures.Allow(ip)
		// The e-mail is never recorded: it may be a password typed in the
		// wrong field.
		s.log.WarnContext(ctx, "failed login", "ip", ip)
		accountID, err := s.users.AccountID(ctx, email)
		if err != nil {
			return Session{}, err
		}
		if err := s.store.FailedLogin(ctx, accountID); err != nil {
			return Session{}, err
		}
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, err
	}
	s.accountFailures.Reset(account)

	now := s.now()
	refresh := NewRefreshToken()
	if err := s.store.Create(ctx, u.ID, uuid.New(), refresh.Hash, now.Add(RefreshTokenTTL)); err != nil {
		return Session{}, fmt.Errorf("save the session: %w", err)
	}
	s.log.InfoContext(ctx, "login", "user_id", u.ID)
	return s.session(u, refresh, now)
}

// Refresh rotates the refresh token and issues a new access token. A token
// already used revokes the whole session.
func (s *Service) Refresh(ctx context.Context, plain string) (Session, error) {
	if plain == "" {
		return Session{}, ErrSessionInvalid
	}
	now := s.now()
	next := NewRefreshToken()
	userID, familyID, err := s.store.Rotate(ctx, HashRefresh(plain), next.Hash, now, now.Add(RefreshTokenTTL))
	if errors.Is(err, ErrRefreshReused) {
		s.log.WarnContext(ctx, "refresh token reused: session revoked", "user_id", userID, "family_id", familyID)
		return Session{}, ErrRefreshReused
	}
	if err != nil {
		return Session{}, err
	}

	u, err := s.users.GetActive(ctx, userID)
	if errors.Is(err, users.ErrNotFound) {
		// Deactivated (or deleted) after the login: the session ends here.
		if err := s.store.RevokeFamily(ctx, familyID); err != nil {
			return Session{}, err
		}
		return Session{}, ErrSessionInvalid
	}
	if err != nil {
		return Session{}, err
	}
	return s.session(u, next, now)
}

// Logout revokes the session of the refresh token. Without a token, it does
// nothing.
func (s *Service) Logout(ctx context.Context, plain string) error {
	if plain == "" {
		return nil
	}
	return s.store.RevokeFamilyOf(ctx, HashRefresh(plain))
}

// Me returns the user of the current session.
func (s *Service) Me(ctx context.Context, p identity.Principal) (users.User, error) {
	u, err := s.users.GetActive(ctx, p.UserID)
	if errors.Is(err, users.ErrNotFound) {
		return users.User{}, identity.ErrUnauthenticated
	}
	return u, err
}

// Verify checks an access token (used by the middleware).
func (s *Service) Verify(token string) (identity.Principal, error) {
	return s.tokens.Verify(token, s.now())
}

func (s *Service) session(u users.User, refresh RefreshToken, now time.Time) (Session, error) {
	access, err := s.tokens.Issue(identity.Principal{UserID: u.ID, Role: u.Role}, now)
	if err != nil {
		return Session{}, fmt.Errorf("issue the access token: %w", err)
	}
	return Session{AccessToken: access, ExpiresIn: AccessTokenTTL, User: u, Refresh: refresh}, nil
}
