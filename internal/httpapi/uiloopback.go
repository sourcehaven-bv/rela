package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// apiEdgeKey marks a context that passed the /api/ identity edge. Its value
// is an [apiEdge].
type apiEdgeKey struct{}

// apiEdge records when a request passed the /api/ edge and whether its own
// method was a write. A context marked by a read may only read through
// [uiLoopback], so a GET handler or a watch round cannot write as the user.
type apiEdge struct {
	at     time.Time
	writes bool
}

func withAPIEdge(ctx context.Context, at time.Time, writes bool) context.Context {
	return context.WithValue(ctx, apiEdgeKey{}, apiEdge{at: at, writes: writes})
}

func apiEdgeFrom(ctx context.Context) (apiEdge, bool) {
	e, ok := ctx.Value(apiEdgeKey{}).(apiEdge)
	return e, ok
}

// freshAPIEdge returns the mark of ctx when it is younger than
// [uihost.APIEdgeMaxAge] and the credential on ctx has not expired.
func freshAPIEdge(ctx context.Context) (apiEdge, bool) {
	e, ok := apiEdgeFrom(ctx)
	if !ok || nowFunc().Sub(e.at) > uihost.APIEdgeMaxAge {
		return apiEdge{}, false
	}
	if exp, has := credentialExpiry(ctx); has && !nowFunc().Before(exp) {
		return apiEdge{}, false
	}
	return e, true
}

func isReadMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// markAPIEdge marks every request of the /api/ subtree. NewRouter wraps the
// inner mux with it, inside the JWT gate, the principal stamp and the ACL
// request, so the mark means the request passed all three.
func markAPIEdge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withAPIEdge(r.Context(), nowFunc(), !isReadMethod(r.Method))))
	})
}

// requireAPIEdge refuses with 401, before next runs, a request without a
// fresh /api/ edge mark (see freshAPIEdge), and with 405 a write whose mark
// came from a read. It never resolves identity itself.
func requireAPIEdge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e, ok := freshAPIEdge(r.Context())
		if !ok {
			writeV1Error(w, r, http.StatusUnauthorized, "api_edge_required",
				"The request did not pass the API identity edge", "")
			return
		}
		if !e.writes && !isReadMethod(r.Method) {
			writeV1Error(w, r, http.StatusMethodNotAllowed, "api_edge_read_only",
				"A read request cannot write through the API loopback", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loopbackMaxBody caps an answer [uiLoopback] buffers.
const loopbackMaxBody = 32 << 20

// errLoopbackTooLarge is the error of an answer over [loopbackMaxBody].
var errLoopbackTooLarge = fmt.Errorf("api loopback: answer exceeds %d bytes", loopbackMaxBody)

// uiLoopback is [uihost.Host.API]: the v1 routes and the UI routes httpapi
// builds, on their own mux behind [requireAPIEdge] and [responseGates]. A
// UI's own MountAPI routes and the event stream are not on it, so a UI
// cannot reach itself through it. The mux is built on first use, because
// tests swap the ACL after the router is built.
type uiLoopback struct {
	handler func() http.Handler
}

func newUILoopback(a *App) *uiLoopback {
	return &uiLoopback{handler: sync.OnceValue(func() http.Handler {
		mux := http.NewServeMux()
		a.registerAPIV1Routes(mux)
		for _, route := range uiRoutes(a) {
			mux.Handle(route.Pattern, route.Handler)
		}
		return requireAPIEdge(responseGates(mux, a))
	})}
}

// watchSlotsKey marks a Host.Watch round's context with the semaphore that
// bounds its loopback reads ([liveHub.watchRounds]): each read holds a slot
// while it runs, so the UI's own work in the round, such as writing to its
// client, holds none.
type watchSlotsKey struct{}

// RoundTrip serves req in process and returns the buffered answer. A
// handler panic is an error, not a crash: a UI may call it from its own
// goroutines, where an unrecovered panic ends the process. The answer of a
// handler that finished is returned even if req's context ended meanwhile,
// so a committed write is not reported as failed.
func (l *uiLoopback) RoundTrip(req *http.Request) (res *http.Response, err error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	if slots, ok := req.Context().Value(watchSlotsKey{}).(chan struct{}); ok {
		select {
		case slots <- struct{}{}:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		defer func() { <-slots }()
	}
	r := req.Clone(req.Context())
	if r.Body == nil {
		r.Body = http.NoBody
	}
	r.RequestURI = req.URL.RequestURI()
	rec := &loopbackRecorder{header: http.Header{}}
	if perr := serveRecovered(l.handler(), rec, r); perr != nil {
		return nil, perr
	}
	if rec.overflow {
		return nil, errLoopbackTooLarge
	}
	return rec.response(req), nil
}

// serveRecovered runs h and turns a panic into an error.
func serveRecovered(h http.Handler, w http.ResponseWriter, r *http.Request) (err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("api loopback: handler panicked", "path", r.URL.Path, "panic", p)
			err = errLoopbackPanic
		}
	}()
	h.ServeHTTP(w, r)
	return nil
}

// errLoopbackPanic is the error of a handler that panicked.
var errLoopbackPanic = errors.New("api loopback: handler panicked")

// loopbackRecorder buffers one answer up to [loopbackMaxBody]. Like a real
// server it fixes the header at WriteHeader, ignores informational codes
// and sniffs a missing Content-Type.
type loopbackRecorder struct {
	header   http.Header
	sent     http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (w *loopbackRecorder) Header() http.Header { return w.header }

func (w *loopbackRecorder) WriteHeader(status int) {
	if w.status != 0 || status < http.StatusOK {
		return
	}
	w.status = status
	w.sent = w.header.Clone()
}

func (w *loopbackRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		if w.header.Get("Content-Type") == "" {
			w.header.Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.overflow || w.body.Len()+len(b) > loopbackMaxBody {
		w.overflow = true
		return 0, errLoopbackTooLarge
	}
	return w.body.Write(b)
}

func (w *loopbackRecorder) response(req *http.Request) *http.Response {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", w.status, http.StatusText(w.status)),
		StatusCode:    w.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        w.sent,
		Body:          io.NopCloser(bytes.NewReader(w.body.Bytes())),
		ContentLength: int64(w.body.Len()),
		Request:       req,
	}
}

// errWatchNoEdge and the other refusals of liveWatch.watch wrap
// [uihost.ErrWatchRefused].
var (
	errWatchNoEdge   = fmt.Errorf("%w: the context did not pass the API identity edge", uihost.ErrWatchRefused)
	errWatchNoStash  = fmt.Errorf("%w: the edge stashed no principal", uihost.ErrWatchRefused)
	errWatchExpired  = fmt.Errorf("%w: the credential has expired", uihost.ErrWatchRefused)
	errWatchNilRound = errors.New("live watch: nil round")
)
