package relaserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestShutDown_CancelsRequestsAfterTheGrace pins that a request that outlives
// the grace is cancelled instead of left running.
func TestShutDown_CancelsRequestsAfterTheGrace(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}))
	defer ts.Close()
	go func() {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL, http.NoBody)
		if err != nil {
			return
		}
		if res, dErr := http.DefaultClient.Do(req); dErr == nil {
			_ = res.Body.Close()
		}
	}()
	<-started

	require.ErrorIs(t, shutDown(context.Background(), ts.Config, 10*time.Millisecond), context.DeadlineExceeded)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the request was not cancelled")
	}
}

// TestServerClose_WaitsForReplacedGenerations pins that the services stay open
// while a replaced generation is still stopping, and that the wait is bounded.
func TestServerClose_WaitsForReplacedGenerations(t *testing.T) {
	retiring := make(chan struct{})
	s := &server{retiring: retiring}
	s.cur.Store(&generation{})
	require.False(t, s.close(10*time.Millisecond))
}
