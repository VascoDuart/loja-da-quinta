package audit

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/httpapi/gen"
	"github.com/VascoDuart/loja-da-quinta/api/internal/httpapi/problems"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// Endpoints implements the operations of the audit tag of the OpenAPI.
type Endpoints struct {
	svc *Service
	log *slog.Logger
}

// NewEndpoints creates the handlers.
func NewEndpoints(svc *Service, log *slog.Logger) *Endpoints { return &Endpoints{svc: svc, log: log} }

const msgForbidden = "Só o gestor pode consultar a auditoria."

func (h *Endpoints) ListAuditEvents(ctx context.Context, req gen.ListAuditEventsRequestObject) (gen.ListAuditEventsResponseObject, error) {
	p := req.Params
	q := Query{}
	if p.ActorId != nil {
		q.ActorID = *p.ActorId
	}
	if p.Entity != nil {
		q.Entity = string(*p.Entity)
	}
	if p.EntityId != nil {
		q.EntityID = *p.EntityId
	}
	if p.From != nil {
		q.From = p.From.Time
	}
	if p.To != nil {
		q.To = p.To.Time
	}
	if p.Before != nil {
		q.Before = *p.Before
	}
	if p.Limit != nil {
		q.Limit = *p.Limit
	}
	actor, _ := identity.From(ctx)
	page, err := h.svc.Search(ctx, actor, q)
	var ve *ValidationError
	switch {
	case errors.Is(err, identity.ErrForbidden):
		return gen.ListAuditEvents403ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusForbidden, msgForbidden)), nil
	case errors.As(err, &ve):
		return gen.ListAuditEvents422ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusUnprocessableEntity, ve.Message)), nil
	case err != nil:
		return nil, err
	}
	out := gen.ListAuditEvents200JSONResponse{Items: make([]gen.AuditEvent, len(page.Events))}
	for i, e := range page.Events {
		out.Items[i] = toAuditEvent(e)
	}
	if page.NextBefore > 0 {
		out.NextBefore = &page.NextBefore
	}
	return out, nil
}

func toAuditEvent(e Event) gen.AuditEvent {
	out := gen.AuditEvent{
		Id: e.ID, CreatedAt: e.CreatedAt, Action: gen.AuditAction(e.Action), Entity: gen.AuditEntity(e.Entity),
		Metadata: e.Metadata,
	}
	if out.Metadata == nil {
		out.Metadata = map[string]any{}
	}
	if e.ActorID != uuid.Nil {
		id := e.ActorID
		out.ActorId = &id
	}
	if e.EntityID != "" {
		id := e.EntityID
		out.EntityId = &id
	}
	if e.IP != "" {
		ip := e.IP
		out.Ip = &ip
	}
	return out
}

// RunAuditIpCleanup is the daily job of RNF-13. Who may call it is decided
// before, by the jobToken scheme of the OpenAPI.
func (h *Endpoints) RunAuditIpCleanup(ctx context.Context, _ gen.RunAuditIpCleanupRequestObject) (gen.RunAuditIpCleanupResponseObject, error) {
	n, err := h.svc.ClearOldIPs(ctx)
	if err != nil {
		return nil, err
	}
	h.log.InfoContext(ctx, "audit IP cleanup job", "cleared", n)
	return gen.RunAuditIpCleanup200JSONResponse{Cleared: n}, nil
}
