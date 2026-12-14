package backendtest

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
)

const (
	// auditMarkerOp is the op of the records [AuditRecords] writes itself.
	auditMarkerOp = "backendtest-marker"
	// auditMarkerTimeout outlasts every retry the audit writer gives one
	// batch: 8 attempts of at most 10 seconds and 16 seconds of backoff.
	auditMarkerTimeout = 2 * time.Minute
	auditPollInterval  = 5 * time.Millisecond
	maxAuditRecords    = 100_000
)

var auditMarkers atomic.Int64

// AuditRecords returns the database audit log of svc, oldest first, and
// false when the build keeps no audit log in a database. The result holds
// every record that svc wrote before the call, except one the sink dropped
// after its last retry, which it logs as audit.write_failed.
//
// The audit sink stores its queue in order on one goroutine. So this
// function queues a marker record and waits until the marker is stored:
// everything queued earlier is then stored too, and a record that is absent
// was not written. Markers are left out of the result.
func AuditRecords(tb TB, svc *appbuild.Services) (recs []audit.Record, ok bool) {
	tb.Helper()
	log := svc.AuditLog()
	if log == nil {
		return nil, false
	}
	marker := fmt.Sprintf("marker %d", auditMarkers.Add(1))
	svc.Audit().Record(audit.Record{Op: auditMarkerOp, Summary: marker})

	ctx, cancel := context.WithTimeout(context.Background(), auditMarkerTimeout)
	defer cancel()
	for {
		entries, err := log.Records(ctx, 0, maxAuditRecords)
		if err != nil {
			tb.Fatalf("read the audit log while waiting for %s: %v", marker, err)
			return nil, true
		}
		if recs, stored := splitAuditMarkers(entries, marker); stored {
			return recs, true
		}
		select {
		case <-ctx.Done():
			tb.Fatalf("the audit writer did not store %s within %s", marker, auditMarkerTimeout)
			return nil, true
		case <-time.After(auditPollInterval):
		}
	}
}

// splitAuditMarkers returns the records of entries that are not markers, and
// whether marker is among the markers.
func splitAuditMarkers(entries []audit.Entry, marker string) (recs []audit.Record, stored bool) {
	for _, e := range entries {
		if e.Record.Op != auditMarkerOp {
			recs = append(recs, e.Record)
			continue
		}
		stored = stored || e.Record.Summary == marker
	}
	return recs, stored
}
