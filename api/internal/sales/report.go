package sales

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
)

// Sales reports (UC-08, RF-13): only completed sales count, and days are days
// in Lisbon. The repository adds up by day and payment method; the weeks, the
// months and the totals are put together here.

// GroupBy is the size of the periods of a report.
type GroupBy string

const (
	GroupByDay   GroupBy = "day"
	GroupByWeek  GroupBy = "week"
	GroupByMonth GroupBy = "month"
)

const (
	// MaxReportDays is the longest range of a report: two years.
	MaxReportDays = 731
	// MaxTopProducts is how many products a report ranks (the contract says
	// the same).
	MaxTopProducts = 10
)

// ReportQuery asks for the report of the calendar days From to To, both
// included. Only the date of each counts.
type ReportQuery struct {
	From    time.Time
	To      time.Time
	GroupBy GroupBy
}

// Validate checks the range.
func (q ReportQuery) Validate() error {
	from, to := calendarDay(q.From), calendarDay(q.To)
	if to.Before(from) {
		return &ValidationError{Field: "from", Message: "O dia inicial tem de ser anterior ou igual ao dia final."}
	}
	if to.After(from.AddDate(0, 0, MaxReportDays-1)) {
		return &ValidationError{Field: "to", Message: "Um relatório cobre no máximo 2 anos (731 dias). Escolhe um intervalo mais curto."}
	}
	return nil
}

// DaySales is what was sold on one day in Lisbon with one payment method.
type DaySales struct {
	Day        time.Time
	Payment    Payment
	SaleCount  int64
	TotalCents int64
	VatCents   int64
}

// ProductSales is what was sold of one product in the range.
type ProductSales struct {
	ProductID uuid.UUID
	// ProductName is the name on the most recent sale of the range.
	ProductName   string
	Unit          string
	QuantityMilli int64
	TotalCents    int64
}

// ReportData is what the repository reads for a report.
type ReportData struct {
	Days []DaySales
	// TopProducts is ordered by value sold, the highest first.
	TopProducts []ProductSales
}

// Totals adds up sales. VatCents is the VAT contained in TotalCents.
type Totals struct {
	SaleCount  int64
	TotalCents int64
	VatCents   int64
}

func (t *Totals) add(d DaySales) {
	t.SaleCount += d.SaleCount
	t.TotalCents += d.TotalCents
	t.VatCents += d.VatCents
}

// Period is a day, a week or a month of a report. Start is the day, the
// Monday of the week or the first of the month, even when the range starts
// later: only the days of the range count.
type Period struct {
	Start time.Time
	Totals
}

// PaymentTotals adds up the sales of one payment method.
type PaymentTotals struct {
	Payment    Payment
	SaleCount  int64
	TotalCents int64
}

// Report is the sales report of a range of days.
type Report struct {
	Query  ReportQuery
	Totals Totals
	// Periods has every period of the range, oldest first.
	Periods []Period
	// Payments has every payment method, with or without sales.
	Payments    []PaymentTotals
	TopProducts []ProductSales
}

// BuildReport puts a report together from the sales added up by day. The
// query is valid and the days are inside its range.
func BuildReport(q ReportQuery, data ReportData) Report {
	r := Report{
		Query:       q,
		Payments:    []PaymentTotals{{Payment: PaymentCash}, {Payment: PaymentMBWay}},
		TopProducts: append([]ProductSales{}, data.TopProducts...),
	}
	index := map[time.Time]int{}
	for day, to := calendarDay(q.From), calendarDay(q.To); !day.After(to); day = day.AddDate(0, 0, 1) {
		start := periodStart(day, q.GroupBy)
		if _, seen := index[start]; !seen {
			index[start] = len(r.Periods)
			r.Periods = append(r.Periods, Period{Start: start})
		}
	}
	for _, d := range data.Days {
		r.Totals.add(d)
		if i, ok := index[periodStart(calendarDay(d.Day), q.GroupBy)]; ok {
			r.Periods[i].add(d)
		}
		for i := range r.Payments {
			if r.Payments[i].Payment == d.Payment {
				r.Payments[i].SaleCount += d.SaleCount
				r.Payments[i].TotalCents += d.TotalCents
			}
		}
	}
	return r
}

// calendarDay keeps only the date, as midnight UTC.
func calendarDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// periodStart returns the first day of the period of a calendar day. Weeks
// start on Monday.
func periodStart(day time.Time, g GroupBy) time.Time {
	switch g {
	case GroupByWeek:
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	case GroupByMonth:
		return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	default:
		return day
	}
}

// Report returns the sales report of a range of days in Lisbon. Only the
// manager.
func (s *Service) Report(ctx context.Context, actor identity.Principal, q ReportQuery) (Report, error) {
	if err := requireGestor(actor); err != nil {
		return Report{}, err
	}
	if err := q.Validate(); err != nil {
		return Report{}, err
	}
	from, _ := DayBounds(q.From)
	_, to := DayBounds(q.To)
	data, err := s.repo.ReportData(ctx, from, to, MaxTopProducts)
	if err != nil {
		return Report{}, err
	}
	return BuildReport(q, data), nil
}
