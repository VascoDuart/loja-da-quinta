package httpserver

import (
	"net/http/httptest"
	"testing"
)

// Every scheduled job gets the longer timeout; a job missing from the match
// would be cut at the default 10 s while the database wakes up.
func TestJobLimitsMatchEveryJob(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{"POST", BasePath + "/jobs/stock-alerts", true},
		{"POST", BasePath + "/jobs/audit-ip-cleanup", true},
		{"GET", BasePath + "/jobs/stock-alerts", false},
		{"POST", BasePath + "/sales", false},
	} {
		if got := jobLimits.Match(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.want {
			t.Errorf("%s %s: match = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}
