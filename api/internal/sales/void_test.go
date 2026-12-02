package sales

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

var manager = identity.Principal{UserID: uuid.New(), Role: identity.RoleGestor}

func TestOnlyTheManagerVoidsOrListsSales(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeProducts(catalogOf(tomato)), time.Now)
	if _, err := svc.Void(context.Background(), clerk, uuid.New(), "engano"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("clerk void: got %v, want ErrForbidden", err)
	}
	if _, err := svc.ListDay(context.Background(), clerk, time.Time{}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("clerk list: got %v, want ErrForbidden", err)
	}
	if len(repo.voidReasons) != 0 {
		t.Fatalf("the repository was called: %v", repo.voidReasons)
	}
}

func TestVoidReasonIsTrimmedAndChecked(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeProducts(catalogOf(tomato)), time.Now)
	for _, bad := range []string{"", "   ", strings.Repeat("a", MaxReasonRunes+1), "duas\nlinhas"} {
		var ve *ValidationError
		if _, err := svc.Void(context.Background(), manager, uuid.New(), bad); !errors.As(err, &ve) || ve.Field != "reason" {
			t.Errorf("reason %q: got %v, want a reason ValidationError", bad, err)
		}
	}
	if len(repo.voidReasons) != 0 {
		t.Fatalf("an invalid reason reached the repository: %v", repo.voidReasons)
	}
	// 500 characters with accents are 500 runes, not bytes.
	long := strings.Repeat("ã", MaxReasonRunes)
	if _, err := svc.Void(context.Background(), manager, uuid.New(), "  "+long+" "); err != nil {
		t.Fatalf("valid reason: %v", err)
	}
	if repo.voidReasons[0] != long {
		t.Fatalf("the reason was not trimmed: %q", repo.voidReasons[0])
	}
}

// A day of sales is a day in Lisbon: late in the evening in summer it is
// already the next day in UTC terms, and the day the clocks go back has 25
// hours.
func TestListDayUsesTheLisbonDay(t *testing.T) {
	cases := []struct {
		name     string
		now      time.Time
		day      time.Time
		from, to string
	}{
		{"today in summer, 23:30 UTC is already the next day",
			time.Date(2026, 7, 1, 23, 30, 0, 0, time.UTC), time.Time{},
			"2026-07-01T23:00:00Z", "2026-07-02T23:00:00Z"},
		{"today in winter", time.Date(2026, 12, 2, 23, 30, 0, 0, time.UTC), time.Time{},
			"2026-12-02T00:00:00Z", "2026-12-03T00:00:00Z"},
		{"the day the clocks go back has 25 hours", time.Now(), time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC),
			"2026-10-24T23:00:00Z", "2026-10-26T00:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := newFakeRepo()
			svc := NewService(repo, fakeProducts(catalogOf(tomato)), func() time.Time { return c.now })
			if _, err := svc.ListDay(context.Background(), manager, c.day); err != nil {
				t.Fatal(err)
			}
			got := repo.listFrom.UTC().Format(time.RFC3339) + " " + repo.listTo.UTC().Format(time.RFC3339)
			if want := c.from + " " + c.to; got != want {
				t.Fatalf("bounds %s, want %s", got, want)
			}
		})
	}
}
