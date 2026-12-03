// Package auditlog is how a module records an audit event (RF-16, ADR-0017):
// inside the transaction of the change it describes, so that there is never
// a change without its event nor an event without its change. The audit
// module implements the Recorder and owns the table; the other modules only
// know this package, never the audit module.
package auditlog

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Event is one audit entry. Who did it and from which IP come from the
// request context (the session and the client IP), unless ActorID is set.
type Event struct {
	// Action is "entity.verb", for example "product.updated" (the AuditAction
	// enum of the OpenAPI).
	Action string
	// Entity is the kind of record (the AuditEntity enum of the OpenAPI).
	Entity string
	// EntityID identifies the record; empty when there is none.
	EntityID string
	// ActorID overrides the user of the session (the login, which has no
	// session yet). uuid.Nil = the session's user, if any.
	ActorID uuid.UUID
	// Metadata are the details: never passwords, tokens or cookies.
	Metadata map[string]any
}

// Recorder writes an event in the transaction tx.
type Recorder interface {
	Record(ctx context.Context, tx pgx.Tx, e Event) error
}

// Discard is a Recorder that writes nothing, for unit tests with fakes.
var Discard Recorder = discard{}

type discard struct{}

func (discard) Record(context.Context, pgx.Tx, Event) error { return nil }

// Change is a field that changed in an edit.
type Change struct {
	From any `json:"from"`
	To   any `json:"to"`
}

// Changes are the fields that changed in an edit, by name. Unchanged fields
// are never added, so an edit that changes nothing records an empty map.
type Changes map[string]Change

// Field adds a field if it changed.
func Field[T comparable](c Changes, name string, from, to T) {
	if from != to {
		c[name] = Change{From: from, To: to}
	}
}

// Slice adds a list field if it changed.
func Slice[T comparable](c Changes, name string, from, to []T) {
	if !slices.Equal(from, to) {
		c[name] = Change{From: from, To: to}
	}
}
