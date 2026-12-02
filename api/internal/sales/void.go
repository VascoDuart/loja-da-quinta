package sales

import (
	"strings"
	"time"
	_ "time/tzdata" // Lisbon time must not depend on the image's system
	"unicode"
	"unicode/utf8"
)

// MaxReasonRunes is the longest reason of a void, in characters (the same
// limit as stock_movements.reason, where it is recorded).
const MaxReasonRunes = 500

// lisbon is the shop's time zone: a day of sales is a day in Lisbon, even
// with the server in UTC.
var lisbon = mustLoad("Europe/Lisbon")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// VoidReason trims the reason of a void and checks it: required, at most
// MaxReasonRunes characters, one line of text.
func VoidReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	n := utf8.RuneCountInString(reason)
	if n == 0 {
		return "", &ValidationError{Field: "reason", Message: "Indica o motivo da anulação."}
	}
	if n > MaxReasonRunes {
		return "", &ValidationError{Field: "reason", Message: "O motivo pode ter no máximo 500 caracteres."}
	}
	if strings.IndexFunc(reason, unicode.IsControl) >= 0 {
		return "", &ValidationError{Field: "reason", Message: "O motivo tem de ser uma linha de texto, sem caracteres de controlo."}
	}
	return reason, nil
}

// DayBounds returns when a calendar day in Lisbon starts and when the next
// one starts, as instants. Only the date of day counts. Daylight saving
// changes make some days 23 or 25 hours long.
func DayBounds(day time.Time) (from, to time.Time) {
	y, m, d := day.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, lisbon), time.Date(y, m, d+1, 0, 0, 0, 0, lisbon)
}

// Today returns the calendar day in Lisbon at instant now.
func Today(now time.Time) time.Time {
	y, m, d := now.In(lisbon).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
