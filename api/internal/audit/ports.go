package audit

import "context"

// Repo reads the audit log and clears the old IPs.
type Repo interface {
	// List returns up to w.Limit+1 events of the window, newest first (one
	// more than the page, to know whether there is a next one).
	List(ctx context.Context, w Window) ([]Event, error)
	// ClearOldIPs removes the IP of the events older than 90 days and
	// returns how many it changed. When it changes any, it records that in
	// the same transaction.
	ClearOldIPs(ctx context.Context) (int64, error)
}
