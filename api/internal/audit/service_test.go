package audit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

type fakeRepo struct {
	events []Event
	got    Window
}

func (f *fakeRepo) List(_ context.Context, w Window) ([]Event, error) {
	f.got = w
	if len(f.events) > w.Limit+1 {
		return f.events[:w.Limit+1], nil
	}
	return f.events, nil
}

func (f *fakeRepo) ClearOldIPs(context.Context) (int64, error) { return 0, nil }

var (
	gestor      = identity.Principal{UserID: uuid.New(), Role: identity.RoleGestor}
	funcionario = identity.Principal{UserID: uuid.New(), Role: identity.RoleFuncionario}
	// 23:30 in Lisbon on 2 December (UTC+0 in winter) and 00:30 on 2 July
	// (UTC+1 in summer: still 1 July in UTC).
	winterNight = time.Date(2026, 12, 2, 23, 30, 0, 0, time.UTC)
	summerNight = time.Date(2026, 7, 1, 23, 30, 0, 0, time.UTC)
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestSearchIsOnlyForTheManager(t *testing.T) {
	svc := NewService(&fakeRepo{}, func() time.Time { return winterNight })
	if _, err := svc.Search(context.Background(), funcionario, Query{}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("want ErrForbidden, got %v", err)
	}
	if _, err := svc.Search(context.Background(), identity.Principal{Role: identity.RoleGestor}, Query{}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a manager without a user id must be refused, got %v", err)
	}
}

func TestResolveDefaultsToTheLastSevenLisbonDays(t *testing.T) {
	w, err := Query{}.Resolve(summerNight)
	if err != nil {
		t.Fatal(err)
	}
	lisbon := time.FixedZone("WEST", 3600)
	if !w.FromTime.Equal(time.Date(2026, 6, 26, 0, 0, 0, 0, lisbon)) || !w.ToTime.Equal(time.Date(2026, 7, 3, 0, 0, 0, 0, lisbon)) {
		t.Errorf("want 26 June to 2 July in Lisbon, got %v to %v", w.FromTime, w.ToTime)
	}
	if w.Limit != DefaultLimit {
		t.Errorf("want the default limit, got %d", w.Limit)
	}
}

func TestResolveRefusesBadPeriods(t *testing.T) {
	for name, q := range map[string]Query{
		"from after to":           {From: day(2026, 12, 2), To: day(2026, 12, 1)},
		"more than 366 days":      {From: day(2025, 12, 1), To: day(2026, 12, 2)},
		"entityId without entity": {EntityID: "x"},
	} {
		var ve *ValidationError
		if _, err := q.Resolve(winterNight); !errors.As(err, &ve) {
			t.Errorf("%s: want a ValidationError, got %v", name, err)
		}
	}
	if _, err := (Query{From: day(2025, 12, 2), To: day(2026, 12, 2)}).Resolve(winterNight); err != nil {
		t.Errorf("366 days is allowed: %v", err)
	}
}

func TestSearchPagesWithTheLastIDOfThePage(t *testing.T) {
	repo := &fakeRepo{events: []Event{{ID: 9}, {ID: 7}, {ID: 4}}}
	svc := NewService(repo, func() time.Time { return winterNight })

	page, err := svc.Search(context.Background(), gestor, Query{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 2 || page.NextBefore != 7 {
		t.Errorf("want 2 events and nextBefore 7, got %d and %d", len(page.Events), page.NextBefore)
	}

	page, err = svc.Search(context.Background(), gestor, Query{Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 3 || page.NextBefore != 0 {
		t.Errorf("the last page has no nextBefore: %d events, nextBefore %d", len(page.Events), page.NextBefore)
	}

	if _, err := svc.Search(context.Background(), gestor, Query{Limit: 1000}); err != nil || repo.got.Limit != MaxLimit {
		t.Errorf("the limit is capped at %d, got %d (%v)", MaxLimit, repo.got.Limit, err)
	}
}
