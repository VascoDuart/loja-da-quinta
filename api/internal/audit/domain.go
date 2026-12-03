// Package audit is the audit log (RF-16, RF-17, RNF-13, ADR-0017): it
// records the events the other modules send through auditlog.Recorder, lets
// the manager search them and clears the IPs older than 90 days.
package audit

import (
	"time"
	_ "time/tzdata" // Lisbon time must not depend on the image's system

	"github.com/google/uuid"
)

// Limits of a search.
const (
	DefaultDays  = 7
	MaxDays      = 366
	DefaultLimit = 50
	MaxLimit     = 200
)

// Event is a recorded event, as the search returns it.
type Event struct {
	ID        int64
	CreatedAt time.Time
	ActorID   uuid.UUID // uuid.Nil: no user (a failed login, the command line)
	Action    string
	Entity    string
	EntityID  string
	IP        string // empty after 90 days
	Metadata  map[string]any
}

// Query is a search. From and To are calendar days in Lisbon (only the date
// counts), both included; zero means the default.
type Query struct {
	ActorID  uuid.UUID
	Entity   string
	EntityID string
	From     time.Time
	To       time.Time
	Before   int64
	Limit    int
}

// Page is a page of events, newest first. NextBefore is 0 on the last page.
type Page struct {
	Events     []Event
	NextBefore int64
}

// Window is a search ready for the store: instants instead of days.
type Window struct {
	Query
	FromTime, ToTime time.Time
}

var lisbon = mustLoad("Europe/Lisbon")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Resolve fills in the defaults of a search and checks it. now is the
// current instant.
func (q Query) Resolve(now time.Time) (Window, error) {
	if q.EntityID != "" && q.Entity == "" {
		return Window{}, &ValidationError{Field: "entityId", Message: "Para procurar um registo, escolhe também a entidade."}
	}
	if q.To.IsZero() {
		y, m, d := now.In(lisbon).Date()
		q.To = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	if q.From.IsZero() {
		q.From = q.To.AddDate(0, 0, -(DefaultDays - 1))
	}
	if q.From.After(q.To) {
		return Window{}, &ValidationError{Field: "from", Message: "A data de início tem de ser anterior ou igual à data de fim."}
	}
	if days(q.From, q.To) > MaxDays {
		return Window{}, &ValidationError{Field: "from", Message: "Escolhe um período de no máximo 366 dias."}
	}
	if q.Limit <= 0 {
		q.Limit = DefaultLimit
	}
	q.Limit = min(q.Limit, MaxLimit)
	fy, fm, fd := q.From.Date()
	ty, tm, td := q.To.Date()
	return Window{
		Query:    q,
		FromTime: time.Date(fy, fm, fd, 0, 0, 0, 0, lisbon),
		ToTime:   time.Date(ty, tm, td+1, 0, 0, 0, 0, lisbon),
	}, nil
}

// days counts the calendar days from from to to, both included.
func days(from, to time.Time) int {
	fy, fm, fd := from.Date()
	ty, tm, td := to.Date()
	a := time.Date(fy, fm, fd, 0, 0, 0, 0, time.UTC)
	b := time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours()/24) + 1
}
