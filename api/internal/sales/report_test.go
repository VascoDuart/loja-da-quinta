package sales

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestOnlyTheManagerReadsReports(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeProducts(catalogOf(tomato)), time.Now)
	q := ReportQuery{From: date(2026, 11, 1), To: date(2026, 11, 30), GroupBy: GroupByDay}
	if _, err := svc.Report(context.Background(), clerk, q); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("clerk: got %v, want ErrForbidden", err)
	}
	if !repo.reportFrom.IsZero() {
		t.Fatal("the repository was called")
	}
}

func TestReportRangeIsChecked(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeProducts(catalogOf(tomato)), time.Now)
	from := date(2025, 1, 1)
	cases := map[string]struct {
		to time.Time
		ok bool
	}{
		"to before from":   {date(2024, 12, 31), false},
		"one day":          {from, true},
		"exactly 731 days": {from.AddDate(0, 0, MaxReportDays-1), true},
		"one day too long": {from.AddDate(0, 0, MaxReportDays), false},
	}
	for name, c := range cases {
		_, err := svc.Report(context.Background(), manager, ReportQuery{From: from, To: c.to, GroupBy: GroupByDay})
		var ve *ValidationError
		if c.ok && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !c.ok && !errors.As(err, &ve) {
			t.Errorf("%s: got %v, want a ValidationError", name, err)
		}
	}
}

// The repository gets the instants that limit the days in Lisbon: from
// midnight of the first day to midnight after the last one.
func TestReportAsksForTheLisbonDays(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeProducts(catalogOf(tomato)), time.Now)
	q := ReportQuery{From: date(2026, 7, 1), To: date(2026, 7, 2), GroupBy: GroupByDay}
	if _, err := svc.Report(context.Background(), manager, q); err != nil {
		t.Fatal(err)
	}
	// Summer time: Lisbon is one hour ahead of UTC.
	wantFrom := time.Date(2026, 6, 30, 23, 0, 0, 0, time.UTC)
	wantTo := time.Date(2026, 7, 2, 23, 0, 0, 0, time.UTC)
	if !repo.reportFrom.Equal(wantFrom) || !repo.reportTo.Equal(wantTo) {
		t.Errorf("bounds [%s, %s), want [%s, %s)", repo.reportFrom.UTC(), repo.reportTo.UTC(), wantFrom, wantTo)
	}
}

func TestBuildReportAddsUpByPeriodAndPayment(t *testing.T) {
	days := []DaySales{
		{Day: date(2026, 11, 4), Payment: PaymentCash, SaleCount: 2, TotalCents: 500, VatCents: 28},
		{Day: date(2026, 11, 8), Payment: PaymentMBWay, SaleCount: 1, TotalCents: 300, VatCents: 17},
		{Day: date(2026, 11, 23), Payment: PaymentCash, SaleCount: 1, TotalCents: 100, VatCents: 6},
	}
	top := []ProductSales{{ProductID: uuid.New(), ProductName: "Tomate", Unit: "kg", QuantityMilli: 2500, TotalCents: 900}}
	// Wednesday 4 to Monday 23: the first week is cut and starts on Monday 2.
	r := BuildReport(ReportQuery{From: date(2026, 11, 4), To: date(2026, 11, 23), GroupBy: GroupByWeek},
		ReportData{Days: days, TopProducts: top})

	if r.Totals != (Totals{SaleCount: 4, TotalCents: 900, VatCents: 51}) {
		t.Errorf("totals %+v", r.Totals)
	}
	want := []Period{
		{Start: date(2026, 11, 2), Totals: Totals{SaleCount: 3, TotalCents: 800, VatCents: 45}},
		{Start: date(2026, 11, 9)},
		{Start: date(2026, 11, 16)},
		{Start: date(2026, 11, 23), Totals: Totals{SaleCount: 1, TotalCents: 100, VatCents: 6}},
	}
	if len(r.Periods) != len(want) {
		t.Fatalf("periods %+v", r.Periods)
	}
	for i, p := range r.Periods {
		if p != want[i] {
			t.Errorf("period %d: %+v, want %+v", i, p, want[i])
		}
	}
	wantPayments := []PaymentTotals{
		{Payment: PaymentCash, SaleCount: 3, TotalCents: 600},
		{Payment: PaymentMBWay, SaleCount: 1, TotalCents: 300},
	}
	if len(r.Payments) != 2 || r.Payments[0] != wantPayments[0] || r.Payments[1] != wantPayments[1] {
		t.Errorf("payments %+v", r.Payments)
	}
	if len(r.TopProducts) != 1 || r.TopProducts[0] != top[0] {
		t.Errorf("top products %+v", r.TopProducts)
	}
}

// Every period of the range is there, also without sales: no gaps over a
// month end, a year end or a daylight saving change.
func TestBuildReportFillsEveryPeriod(t *testing.T) {
	cases := map[string]struct {
		q     ReportQuery
		n     int
		first time.Time
		last  time.Time
	}{
		"days over the clock change": {
			ReportQuery{From: date(2026, 10, 24), To: date(2026, 10, 26), GroupBy: GroupByDay},
			3, date(2026, 10, 24), date(2026, 10, 26),
		},
		"months over the year end, from the 31st": {
			ReportQuery{From: date(2026, 10, 31), To: date(2027, 3, 1), GroupBy: GroupByMonth},
			6, date(2026, 10, 1), date(2027, 3, 1),
		},
		"a Sunday belongs to the week of the Monday before": {
			ReportQuery{From: date(2027, 1, 3), To: date(2027, 1, 3), GroupBy: GroupByWeek},
			1, date(2026, 12, 28), date(2026, 12, 28),
		},
	}
	for name, c := range cases {
		r := BuildReport(c.q, ReportData{})
		if len(r.Periods) != c.n || !r.Periods[0].Start.Equal(c.first) || !r.Periods[len(r.Periods)-1].Start.Equal(c.last) {
			t.Errorf("%s: %+v", name, r.Periods)
		}
		if len(r.Payments) != 2 || r.TopProducts == nil {
			t.Errorf("%s: want both payments and an empty (not nil) list of products", name)
		}
	}
}
