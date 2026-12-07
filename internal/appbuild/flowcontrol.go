package appbuild

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flow"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg"
	"github.com/Sourcehaven-BV/rela/internal/flowengine"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// ErrFlowPermission answers a start or cancel by a principal that holds
// none of the flow's manual start permissions on the subject.
var ErrFlowPermission = errors.New("flows: permission denied")

// FlowControl starts, cancels and lists runs on behalf of the principal
// bound to ctx. It is the authorization layer above [flowengine.Engine],
// which trusts its caller.
//
// Reads go through the gated reader, so a subject or run header the
// caller cannot read answers not-found. A start or cancel needs a
// permission of one of the flow's `on: manual` starts, held for the
// subject (global roles and roles conferred through the graph). Without
// acl.yaml every principal may (the operator shell).
//
// The writes a start or cancel makes are audited with the caller as the
// flow step's By, so the log names who asked.
type FlowControl struct {
	eng  *flowengine.Engine
	d    *acl.Declarative
	rows interface {
		GetAddress(ctx context.Context, addr string) (*entity.Entity, error)
		ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error]
		ListRelationsStrict(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error]
		ResolveHeadersErr(ctx context.Context, refs []entity.Ref) (map[entity.Ref]visibility.ResolvedHeader, error)
	}
	// meta names a run's subject by its display title.
	meta *metamodel.Metamodel
	// holders reads run headers through the row gate with store predicates.
	holders *visibility.HolderLookup
	// raw answers which subjects confer a role on the caller, the store
	// form of the ACL's own role resolution.
	raw store.Store
	// writer writes a step's values as the caller, through the field gate.
	writer *entitymanager.Manager
	// forms bounds what a step may send, per data-entry.yaml form.
	forms stepFormSource
	now   func() time.Time
}

// orphanGrace is how long a header may wait for its run before a cancel
// treats it as left behind: a start writes the header first.
const orphanGrace = time.Minute

// FlowRunHeader is one run as `rela flow runs` lists it, read from its
// `_flow-run` header.
type FlowRunHeader struct {
	ID        string `json:"id"`
	Flow      string `json:"flow"`
	Version   string `json:"version"`
	State     string `json:"state"`
	Status    string `json:"status"`
	Started   string `json:"started"`
	Completed string `json:"completed,omitempty"`
}

// FlowControlFor returns the flow control of s.
//
// Nil: returned when flows.yaml declares no flows.
func FlowControlFor(s *Services) *FlowControl {
	if s.flowEngine == nil {
		return nil
	}
	reader, _, holders := scriptReads(s.store, s.aclDeclarative, s.fieldReads, s.worlds, historySchema(s.meta))
	return &FlowControl{
		eng: s.flowEngine, d: s.aclDeclarative, rows: reader, holders: holders, raw: s.store, meta: s.meta,
		writer: entitymanager.FieldGated(s.entityManager), now: time.Now,
		forms: stepFormSource{cfg: s.cfgLoader, meta: s.meta},
	}
}

// Start starts a run of the named flow on the subject at addr. Its errors
// carry a [flowview] kind.
func (c *FlowControl) Start(ctx context.Context, name, addr string) (flow.RunID, error) {
	id, err := c.start(ctx, name, addr)
	return id, classify(err)
}

func (c *FlowControl) start(ctx context.Context, name, addr string) (flow.RunID, error) {
	f, ok := c.eng.Flow(name)
	if !ok {
		return "", fmt.Errorf("%w: %q", flowengine.ErrUnknownFlow, name)
	}
	perms := manualPermissions(f)
	if len(perms) == 0 {
		return "", fmt.Errorf("%w: flow %q has no `on: manual` start", errFlowRequest, name)
	}
	subject, err := c.read(ctx, addr)
	if err != nil {
		return "", err
	}
	if subject.Type != f.Subject() {
		return "", fmt.Errorf("%w: flow %q runs on %s, and %s is a %s", errFlowRequest, name, f.Subject(), subject.ID, subject.Type)
	}
	if authErr := c.authorize(ctx, subject.ID, perms); authErr != nil {
		return "", authErr
	}
	open, err := c.openPermissions(ctx, f, subject)
	if err != nil {
		return "", err
	}
	if len(open) == 0 {
		return "", fmt.Errorf("%w: flow %q on %s", errFlowCondition, name, subject.ID)
	}
	if authErr := c.authorize(ctx, subject.ID, open); authErr != nil {
		return "", authErr
	}
	return c.eng.Start(byCaller(ctx), name, subject.Ref())
}

// Startable names the flows the caller may start by hand on the entity at
// addr: each flow on its type with an `on: manual` start whose `when:`
// holds for it and whose permission the caller holds for it, as
// [FlowControl.Start] checks. It does not look at `per_subject:`. Its
// errors carry a [flowview] kind.
func (c *FlowControl) Startable(ctx context.Context, addr string) ([]string, error) {
	out, err := c.startable(ctx, addr)
	return out, classify(err)
}

func (c *FlowControl) startable(ctx context.Context, addr string) ([]string, error) {
	subject, err := c.read(ctx, addr)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range c.eng.Flows() {
		if f.Subject() != subject.Type || len(manualPermissions(f)) == 0 {
			continue
		}
		perms, err := c.openPermissions(ctx, f, subject)
		if err != nil {
			return nil, err
		}
		if len(perms) == 0 {
			continue
		}
		err = c.authorize(ctx, subject.ID, perms)
		if errors.Is(err, ErrFlowPermission) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, f.Name())
	}
	return out, nil
}

// byCaller stamps the caller as the By of the flow step ctx carries.
func byCaller(ctx context.Context) context.Context {
	return audit.WithFlowStep(ctx, audit.FlowStep{By: principal.From(ctx).User})
}

// Cancel cancels the unfinished run id. The permissions are the manage
// permissions of the flow version the run follows; for a run whose version
// no longer compiles, those of the current flow.
//
// A header left without a run (a crash between the two writes) is closed
// as cancelled once it is older than orphanGrace, on the same permissions.
// Its errors carry a [flowview] kind.
func (c *FlowControl) Cancel(ctx context.Context, id flow.RunID) error {
	return classify(c.cancel(ctx, id))
}

func (c *FlowControl) cancel(ctx context.Context, id flow.RunID) error {
	hdr, err := c.header(ctx, id)
	if err != nil {
		return err
	}
	run, err := c.eng.Run(ctx, id)
	if errors.Is(err, flowengine.ErrRunNotFound) {
		return c.closeOrphan(ctx, hdr)
	}
	if err != nil {
		return err
	}
	if err := c.authorize(ctx, run.Subject.ID, c.runManagePermissions(ctx, c.eng.FlowCache(), run)); err != nil {
		return err
	}
	return c.eng.Cancel(byCaller(ctx), id)
}

// closeOrphan closes the header hdr of a run that is not stored.
func (c *FlowControl) closeOrphan(ctx context.Context, hdr *entity.Entity) error {
	if flow.Status(propString(hdr, metamodel.FlowRunPropStatus)).Terminal() {
		return flowengine.ErrRunNotFound
	}
	// A backend may hand the datetime back as RFC 3339 text.
	started, err := time.Parse(time.RFC3339, propString(hdr, metamodel.FlowRunPropStarted))
	if err == nil && c.now().Sub(started) < orphanGrace {
		return fmt.Errorf("%w: run %s is still starting; try again in a minute", errFlowBusy, hdr.ID)
	}
	var subject string
	for r, err := range c.rows.ListRelationsStrict(ctx, store.RelationQuery{
		From: hdr.ID, Type: entity.CarriesRelation,
	}) {
		if err != nil {
			return err
		}
		subject = r.To
	}
	if subject == "" {
		return flowengine.ErrRunNotFound
	}
	var perms []string
	if f, ok := c.eng.Flow(propString(hdr, metamodel.FlowRunPropFlow)); ok {
		perms = managePermissions(f)
	}
	if err := c.authorize(ctx, subject, perms); err != nil {
		return err
	}
	return c.eng.CloseHeader(byCaller(ctx), flow.RunID(hdr.ID))
}

// Runs lists the run headers the caller can read, newest first. A
// non-empty name keeps one flow's runs.
func (c *FlowControl) Runs(ctx context.Context, name string) ([]FlowRunHeader, error) {
	var out []FlowRunHeader
	q := store.EntityQuery{Type: entity.FlowRunType, Faces: store.AllFaces()}
	for e, err := range c.rows.ListEntities(ctx, q) {
		if err != nil {
			return nil, err
		}
		h := FlowRunHeader{
			ID:        e.ID,
			Flow:      propString(e, metamodel.FlowRunPropFlow),
			Version:   propString(e, metamodel.FlowRunPropVersion),
			State:     propString(e, metamodel.FlowRunPropState),
			Status:    propString(e, metamodel.FlowRunPropStatus),
			Started:   propString(e, metamodel.FlowRunPropStarted),
			Completed: propString(e, metamodel.FlowRunPropCompleted),
		}
		if name != "" && h.Flow != name {
			continue
		}
		out = append(out, h)
	}
	slices.SortStableFunc(out, func(a, b FlowRunHeader) int {
		return cmp.Or(
			cmp.Compare(b.Started, a.Started),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out, nil
}

func (c *FlowControl) read(ctx context.Context, addr string) (*entity.Entity, error) {
	e, err := c.rows.GetAddress(ctx, addr)
	if isNotFound(err) {
		return nil, fmt.Errorf("%w: %s", flowengine.ErrSubjectNotFound, addr)
	}
	return e, err
}

// authorize checks that the caller holds one of perms for the subject.
// Without acl.yaml it allows everything.
//
//archplan:guard=authz reason="flow start, cancel and manage: the caller holds a flow permission on the subject"
func (c *FlowControl) authorize(ctx context.Context, subjectID string, perms []string) error {
	if c.d == nil {
		return nil
	}
	req, err := c.d.RequestFrom(ctx)
	if err != nil {
		return err
	}
	for _, p := range perms {
		if req.HoldsPermissionForEntity(ctx, subjectID, p) {
			return nil
		}
	}
	if len(perms) == 0 {
		return fmt.Errorf("%w: the flow has no `on: manual` start", ErrFlowPermission)
	}
	return fmt.Errorf("%w: needs permission %v", ErrFlowPermission, perms)
}

// managePermissions are the permissions that cancel or retry a run of f
// and show how it works: its `manage:` permission, or else those of its
// manual starts.
func managePermissions(f *flowcfg.Flow) []string {
	if p := f.ManagePermission(); p != "" {
		return []string{p}
	}
	return manualPermissions(f)
}

// openPermissions are the permissions of the manual starts of f whose
// `when:` holds for subject.
func (c *FlowControl) openPermissions(ctx context.Context, f *flowcfg.Flow, subject *entity.Entity) ([]string, error) {
	starts, err := flowengine.ManualStarts(ctx, c.eng, f, subject.Ref())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(starts))
	for _, s := range starts {
		if s.Permission != "" {
			out = append(out, s.Permission)
		}
	}
	return out, nil
}

func manualPermissions(f *flowcfg.Flow) []string {
	var out []string
	for _, s := range f.Starts() {
		if s.On == flowcfg.StartManual && s.Permission != "" {
			out = append(out, s.Permission)
		}
	}
	return out
}

func isNotFound(err error) bool {
	return errors.Is(err, store.ErrNotFound) || errors.Is(err, entitymanager.ErrEntityNotFound)
}

func propString(e *entity.Entity, key string) string {
	v, ok := e.Properties[key]
	if !ok || v == nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return v
	case time.Time:
		return v.UTC().Format(time.RFC3339)
	default:
		return fmt.Sprint(v)
	}
}
