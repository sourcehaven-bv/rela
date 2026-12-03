// Package pages maps rela onto Halyard pages: it turns the operator's config
// and rela's REST answers into pages, and Halyard submits into REST writes.
// It reads and writes only through the [Reader] and [Writer] it is given,
// computes no aggregate over rows and makes no access decision: every
// answer it maps was gated by rela for the user, and rela checks every
// write again.
package pages

import (
	"context"
	"errors"
	"net/url"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// Reader is what a page build reads from rela.
type Reader interface {
	Schema(ctx context.Context) (*v1.Schema, error)
	Entity(ctx context.Context, plural, id string, rd source.Read) (*v1.Entity, error)
}

// Writer is what a submit writes to rela.
type Writer interface {
	PatchEntity(ctx context.Context, plural, id string, p source.Patch) (*v1.Entity, error)
}

// Built is a page and the GETs under /api/v1 whose changes change it.
type Built struct {
	Page *halyard.Page
	Live []uihost.LiveSub
}

// maxPathBytes caps a Halyard path.
const maxPathBytes = 2048

// Target is a parsed Halyard path.
type Target struct {
	// Segs are the unescaped path segments after the space prefix.
	Segs []string
	// Space is the space a `/s/<space>/` prefix selects; empty for none.
	Space string
	Query url.Values
	// Read carries the `world` and `as_of` query parameters, forwarded on
	// every read the page makes.
	Read source.Read
}

// ParseTarget parses a Halyard path. A path with an empty, `.` or `..`
// segment, or over the length cap, is [server.ErrNotFound].
func ParseTarget(path string) (Target, error) {
	if path == "" || len(path) > maxPathBytes || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return Target{}, server.ErrNotFound
	}
	u, err := url.Parse(path)
	if err != nil || u.Fragment != "" {
		return Target{}, server.ErrNotFound
	}
	segs, ok := splitSegments(u.EscapedPath())
	if !ok {
		return Target{}, server.ErrNotFound
	}
	q := u.Query()
	t := Target{Query: q, Read: source.Read{World: q.Get("world"), AsOf: q.Get("as_of")}}
	if len(segs) >= 2 && segs[0] == "s" {
		t.Space, segs = segs[1], segs[2:]
	}
	t.Segs = segs
	return t, nil
}

func splitSegments(escaped string) ([]string, bool) {
	trimmed := strings.TrimSuffix(strings.TrimPrefix(escaped, "/"), "/")
	if trimmed == "" {
		return nil, true
	}
	raw := strings.Split(trimmed, "/")
	out := make([]string, len(raw))
	for i, r := range raw {
		s, err := url.PathUnescape(r)
		if err != nil || s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\x00") {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

// Input is what one route call works with.
type Input struct {
	Reads  Reader
	Writes Writer
	// Config is the operator's config, read once for the operation.
	Config *v1.Config
	Target Target
	// Args are the values of the pattern's `{name}` segments; "..." holds
	// the rest of the path joined with "/".
	Args map[string]string
}

// SubmitFunc performs action a of a submit on page p.
type SubmitFunc func(ctx context.Context, in Input, p *halyard.Page, a *halyard.Action,
	s *halyard.Submit) (*halyard.Outcome, error)

// Route is one entry of the route table.
type Route struct {
	// Pattern is a path like "entity/{type}/{id}". A segment "{name}"
	// matches any segment; a last segment "..." matches one or more.
	Pattern string
	Build   func(ctx context.Context, in Input) (Built, error)
	// Submit is nil for a route without actions.
	Submit SubmitFunc
}

// Router dispatches Halyard paths to routes.
type Router struct {
	reads  Reader
	writes Writer
	routes []Route
}

// New returns the router over the full route table. Nil: reads and writes
// are rejected.
func New(reads Reader, writes Writer) (*Router, error) {
	return NewWith(reads, writes, Routes())
}

// NewWith returns a router over routes. Nil: reads and writes are rejected.
func NewWith(reads Reader, writes Writer, routes []Route) (*Router, error) {
	if reads == nil || writes == nil {
		return nil, errors.New("pages.New: nil Reader or Writer")
	}
	return &Router{reads: reads, writes: writes, routes: routes}, nil
}

func (r *Router) match(cfg *v1.Config, t Target) (*Route, Input, bool) {
	for i := range r.routes {
		if args, ok := matchPattern(r.routes[i].Pattern, t.Segs); ok {
			return &r.routes[i], Input{Reads: r.reads, Writes: r.writes, Config: cfg, Target: t, Args: args}, true
		}
	}
	return nil, Input{}, false
}

func matchPattern(pattern string, segs []string) (map[string]string, bool) {
	parts := strings.Split(pattern, "/")
	args := map[string]string{}
	for i, p := range parts {
		if p == "..." {
			if i >= len(segs) || i != len(parts)-1 {
				return nil, false
			}
			args["..."] = strings.Join(segs[i:], "/")
			return args, true
		}
		if i >= len(segs) {
			return nil, false
		}
		switch {
		case strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}"):
			args[p[1:len(p)-1]] = segs[i]
		case p != segs[i]:
			return nil, false
		}
	}
	return args, len(parts) == len(segs)
}

// Build builds the page at t. An unknown path is [server.ErrNotFound].
func (r *Router) Build(ctx context.Context, cfg *v1.Config, t Target) (Built, error) {
	route, in, ok := r.match(cfg, t)
	if !ok {
		return Built{}, server.ErrNotFound
	}
	return route.Build(ctx, in)
}

// Submit performs s against page p, which was just built from t for the
// same user. An action not on p is refused with unknown_action.
func (r *Router) Submit(ctx context.Context, cfg *v1.Config, t Target, p *halyard.Page,
	s *halyard.Submit) (*halyard.Outcome, error) {
	route, in, ok := r.match(cfg, t)
	if !ok {
		return nil, server.ErrNotFound
	}
	a, refusal := server.Check(p, s)
	if refusal != nil {
		return Refused(*refusal), nil
	}
	if route.Submit == nil {
		return Refused(halyard.Problem{Code: halyard.CodeUnknownAction, Subject: s.Subject,
			Detail: "This action is not available."}), nil
	}
	return route.Submit(ctx, in, p, a, s)
}
