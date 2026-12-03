package audit

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// Service has the use cases of the audit log.
type Service struct {
	repo Repo
	now  func() time.Time
}

// NewService creates the service.
func NewService(repo Repo, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// Search returns a page of events (UC-11). Only the manager.
func (s *Service) Search(ctx context.Context, actor identity.Principal, q Query) (Page, error) {
	if actor.Role != identity.RoleGestor || actor.UserID == uuid.Nil {
		return Page{}, identity.ErrForbidden
	}
	w, err := q.Resolve(s.now())
	if err != nil {
		return Page{}, err
	}
	events, err := s.repo.List(ctx, w)
	if err != nil {
		return Page{}, err
	}
	page := Page{Events: events}
	if len(events) > w.Limit {
		page.Events = events[:w.Limit]
		page.NextBefore = page.Events[w.Limit-1].ID
	}
	return page, nil
}

// ClearOldIPs is the daily job of RNF-13. Who may call it is decided before,
// by the jobToken scheme of the OpenAPI. Repeating it changes nothing.
func (s *Service) ClearOldIPs(ctx context.Context) (int64, error) {
	return s.repo.ClearOldIPs(ctx)
}
