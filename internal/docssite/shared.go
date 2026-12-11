package docssite

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/docs"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// SharedProject is ONE stood-up temp project shared by every island of ONE
// document: the api{} client and the screenshot{}/page{} capturer both reach
// the same store, the same server, and the same scratch backend.
//
// # Why the two used to be separate, and why that was wrong
//
// api{} and screenshot{} each called standUp independently, so a manual had
// two temp projects with two stores. A write made by an api{} island was
// therefore INVISIBLE to every later figure. That is not a subtle limitation:
// it made the interesting figure of the worlds manual impossible to take. The
// manual can assert that publishing is a copy (an api{} POST), and can then
// only DESCRIBE the consequence in prose, because a screenshot of the
// published face's history would have been taken against a store where the
// copy never happened.
//
// Sharing one project makes the manual a single narrative: islands run
// top-to-bottom, and what an earlier one wrote a later one can photograph.
//
// # Scope is the DOCUMENT
//
// One project per manual, torn down when that manual finishes. Not per
// process: two manuals built in the same run must not see each other's writes,
// or a fixture from one would appear in the other's figures — and the failure
// would depend on build order, which is the worst kind. Not per island either:
// that is what this type exists to stop.
//
// On the postgres build the scratch schema follows the same scope, so a build
// creates ONE schema rather than one per consumer, and drops it CASCADE at
// teardown — including on the error path, since Close is deferred by the
// caller that owns the document.
//
// # Concurrency
//
// The mutex serializes stand-up and seeding. Islands execute sequentially, so
// it is not contended in practice; it is here because Capturer and APIClient
// are distinct objects reaching one holder, and "the doc runtime is
// single-threaded" is not a property this type can see.
//
// Nil: a nil *SharedProject is not usable — use NewSharedProject.
type SharedProject struct {
	projectDir string
	// ui is the UI the server mounts next to the API, or nil for none.
	ui uihost.Builder

	mu sync.Mutex
	// proj is the stood-up project, created on first use by whichever consumer
	// reaches it first.
	proj   *project
	closed bool
}

// NewSharedProject returns a holder for one document's temp project. Nothing is
// stood up yet: a manual with neither api{} nor screenshot{} pays nothing. ui
// is mounted next to the API; nil serves the API only, so screenshot{} and
// page{} cannot run.
func NewSharedProject(projectDir string, ui uihost.Builder) *SharedProject {
	return &SharedProject{projectDir: projectDir, ui: ui}
}

// acquire returns the shared project, standing it up on first use and applying
// any seed ops beyond those already applied.
//
// The seed applies once and accumulates (see project.syncSeed), so a real
// write from an earlier island survives into every later one. needUI is
// checked here rather than at stand-up, because an api{} island, which needs
// no UI, may have stood the project up first.
func (s *SharedProject) acquire(
	ctx context.Context, projectDir string, seed []docs.SeedOp, needUI bool,
) (*project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, errors.New("the document's temp project is closed")
	}

	if needUI && s.ui == nil {
		return nil, errNoUI
	}

	if s.proj == nil {
		dir := projectDir
		if dir == "" {
			dir = s.projectDir
		}
		if dir == "" {
			return nil, errors.New("no project directory to serve (build with --project)")
		}
		p, err := standUp(ctx, dir, seed, s.ui)
		if err != nil {
			return nil, err
		}
		s.proj = p
		return p, nil
	}

	if err := s.proj.syncSeed(ctx, seed); err != nil {
		return nil, fmt.Errorf("seeding: %w", err)
	}
	return s.proj, nil
}

// Site returns the base URL of the document's project with a UI mounted,
// seeded up to spec, after refusing a role the project does not know.
func (s *SharedProject) Site(ctx context.Context, spec docs.CaptureSpec) (string, error) {
	p, err := s.acquire(ctx, spec.ProjectDir, spec.Seed, true)
	if err != nil {
		return "", err
	}
	if err := p.requireKnownRole(spec.As); err != nil {
		return "", err
	}
	return p.server.URL, nil
}

// Close tears down the document's project: server, services, scratch backend
// (DROP SCHEMA CASCADE on postgres), then the temp directory.
//
// Idempotent, and safe to defer on the error path — which is where it matters
// most, since a failed build must not leave a scratch schema behind.
func (s *SharedProject) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.proj != nil {
		s.proj.close()
		s.proj = nil
	}
	return nil
}

// errNoUI is why screenshot{} and page{} cannot run: this rela-docs links no
// UI to render.
var errNoUI = errors.New("this rela-docs links no UI, so screenshot{} and page{} cannot run; " +
	"build the manual with a rela-docs that links a UI and a browser")
