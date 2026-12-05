package halyardui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/pages"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// provider is the Halyard provider of the UI. Each operation reads the
// configuration once and builds pages through the router, which reads rela
// only through Host.API with the operation's context.
type provider struct {
	state  func() uihost.Snapshot
	router *pages.Router
	live   liveBridge
}

func newProvider(state func() uihost.Snapshot, router *pages.Router, live liveBridge) (*provider, error) {
	if state == nil || router == nil || live.watch == nil || live.hub == nil {
		return nil, errors.New("halyardui: provider needs state, router, watch and hub")
	}
	return &provider{state: state, router: router, live: live}, nil
}

func (p *provider) config(ctx context.Context) (*v1.Config, error) {
	snap := p.state()
	if snap.APIConfig == nil {
		return &v1.Config{}, nil
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/_config", http.NoBody)
	if err != nil {
		return nil, err
	}
	cfg := snap.APIConfig(r)
	return &cfg, nil
}

func (p *provider) Shell(ctx context.Context) (*halyard.Shell, error) {
	cfg, err := p.config(ctx)
	if err != nil {
		return nil, err
	}
	return pages.Shell(cfg), nil
}

// Page builds the page at path. On a stream it answers from the live slot
// after the first build, because the stream's own context is too old to
// read rela again; the live bridge builds with fresh round contexts.
func (p *provider) Page(ctx context.Context, path string, caps manifest.Caps) (*halyard.Page, error) {
	s := slotFrom(ctx)
	if s != nil {
		if page, ok, err := s.next(); ok {
			return page, err
		}
	}
	built, err := p.build(ctx, path, caps)
	if err != nil {
		return nil, err
	}
	if s != nil {
		s.start(caps, built.Live, built.Page)
	}
	return built.Page, nil
}

func (p *provider) build(ctx context.Context, path string, caps manifest.Caps) (pages.Built, error) {
	t, err := pages.ParseTarget(path)
	if err != nil {
		return pages.Built{}, err
	}
	cfg, err := p.config(ctx)
	if err != nil {
		return pages.Built{}, err
	}
	built, err := p.router.Build(ctx, cfg, t)
	if err != nil {
		return pages.Built{}, err
	}
	if err := finish(built.Page, path, caps); err != nil {
		return pages.Built{}, err
	}
	return built, nil
}

// finish restricts page to caps and stamps the version, path and position.
// The position is a hash of the rest of the page, so an unchanged page
// keeps its position across builds.
func finish(page *halyard.Page, path string, caps manifest.Caps) error {
	restrict(page, caps)
	page.Halyard, page.Path, page.Position = halyard.Version, path, ""
	b, err := json.Marshal(page)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	page.Position = "p" + hex.EncodeToString(sum[:12])
	return nil
}

// Submit builds the page the submit was made on for the same user and
// performs it there. A page that is gone refuses with a gone frame.
func (p *provider) Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	t, err := pages.ParseTarget(s.Path)
	if err != nil {
		return gone(s.Subject, err), nil
	}
	cfg, err := p.config(ctx)
	if err != nil {
		return nil, err
	}
	built, err := p.router.Build(ctx, cfg, t)
	if errors.Is(err, server.ErrNotFound) || errors.Is(err, server.ErrForbidden) {
		return gone(s.Subject, err), nil
	}
	if err != nil {
		return nil, err
	}
	if err := finish(built.Page, s.Path, caps); err != nil {
		return nil, err
	}
	return pages.Submit(ctx, built, s)
}

func gone(subject string, err error) *halyard.Outcome {
	prob := halyard.Problem{Code: halyard.CodeNotFound, Detail: "No such page."}
	if errors.Is(err, server.ErrForbidden) {
		prob = halyard.Problem{Code: halyard.CodeForbidden, Detail: "You do not have access to this page."}
	}
	out := pages.Refused(halyard.Problem{Code: prob.Code, Subject: subject, Detail: prob.Detail})
	out.Frame = &halyard.Frame{Gone: &prob}
	return out
}

// errNoSlot is the error of Topics for a stream without a built slot.
var errNoSlot = errors.New("halyardui: Topics without a built stream slot")

// Topics starts the live bridge for the stream in ctx and returns the
// stream's own topic. It waits for the first round, which picks up a write
// made since the first build; the binding checks the slot again once it
// subscribed. A page with nothing live, or a watch refused because no user
// is named, is [server.ErrStatic], so the stream ends. Any other refusal
// or failure fails the stream.
func (p *provider) Topics(ctx context.Context, path string) ([]string, error) {
	s := slotFrom(ctx)
	if s == nil {
		return nil, errNoSlot
	}
	subs, caps, ok := s.watchArgs()
	if !ok {
		return nil, errNoSlot
	}
	if len(subs) == 0 {
		return nil, server.ErrStatic
	}
	started := make(chan error, 1)
	build := func(rctx context.Context) (pages.Built, error) { return p.build(rctx, path, caps) }
	go p.live.run(ctx, s, subs, build, started)
	select {
	case err := <-started:
		if errors.Is(err, uihost.ErrWatchAnonymous) {
			return nil, server.ErrStatic
		}
		if err != nil {
			return nil, err
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return []string{s.topic}, nil
}
