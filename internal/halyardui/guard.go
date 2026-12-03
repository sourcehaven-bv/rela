package halyardui

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// guard wraps the Halyard binding. A submit must be application/json, so a
// cross-site form cannot send one without a preflight. A stream counts
// against limit, gets a live slot on its context and a write deadline of
// deadline on every write, so a client that stops reading frees its
// goroutine.
func guard(next http.Handler, limit *streamLimit, deadline time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, Prefix) {
		case "/submit":
			if r.Method == http.MethodPost && !isJSON(r.Header.Get("Content-Type")) {
				writeProblem(w, http.StatusUnsupportedMediaType, "A submit must be application/json.")
				return
			}
		case "/stream":
			if !limit.acquire() {
				writeProblem(w, http.StatusServiceUnavailable, "Too many open streams.")
				return
			}
			defer limit.release()
			r = r.WithContext(withSlot(r.Context(), newSlot()))
			if _, ok := w.(http.Flusher); ok {
				w = &deadlineWriter{ResponseWriter: w, rc: http.NewResponseController(w), d: deadline}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "application/json"
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	code := halyard.CodeInvalid
	if status == http.StatusServiceUnavailable {
		code = halyard.CodeUnavailable
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(halyard.Problem{Code: code, Detail: detail})
}

// streamLimit counts open streams against a cap.
type streamLimit struct {
	open atomic.Int64
	max  int64
}

func newStreamLimit(n int64) *streamLimit { return &streamLimit{max: n} }

func (l *streamLimit) acquire() bool {
	if l.open.Add(1) > l.max {
		l.open.Add(-1)
		return false
	}
	return true
}

func (l *streamLimit) release() { l.open.Add(-1) }

// deadlineWriter sets a write deadline before every write.
type deadlineWriter struct {
	http.ResponseWriter
	rc *http.ResponseController
	d  time.Duration
}

func (w *deadlineWriter) Write(b []byte) (int, error) {
	if err := w.rc.SetWriteDeadline(time.Now().Add(w.d)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return 0, err
	}
	return w.ResponseWriter.Write(b)
}

func (w *deadlineWriter) Flush() { _ = w.rc.Flush() }

func (w *deadlineWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
