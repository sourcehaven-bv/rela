package pages

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vloothuis-lieuwes/halyard-components/go/vocab"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// KanbanReader is what a board build reads besides the [Reader]. The build
// finds it on the Reader by type assertion, so Readers without list support
// still serve the other routes.
type KanbanReader interface {
	List(ctx context.Context, plural string, q url.Values, rd source.Read) (*v1.ListResponse, error)
}

// KanbanWriter is what a board submit writes besides the [Writer], found
// the same way.
type KanbanWriter interface {
	CreateEntity(ctx context.Context, plural string, c source.Create) (*v1.Entity, error)
}

// Board sizes: the cards a lane shows first; the most a "more" link asks
// for, which is rela's per-group cap; and rela's row budget of a grouped
// read, which bounds the groups it returns to budget/per_group.
const (
	boardPerLane    = 25
	boardMaxPerLane = 100
	boardRowBudget  = 1000
)

// filterKey matches the list filter parameters a board forwards, the
// pattern rela's live subscriptions accept.
var filterKey = regexp.MustCompile(`^filter\[[A-Za-z0-9_.-]+\](\[[a-z_]+\])?$`)

// boardKey is the key of a board's live subscription.
const boardKey = "board"

// otherValue is the lane value of a card whose column property is empty.
const otherValue = ""

// boardField is one configured card field.
type boardField struct {
	property, relation, label string
	count, comments           bool
}

// boardSpec is what a board build takes from its config entry.
type boardSpec struct {
	id, title, entity    string
	column, swim         string
	columns, swims       []laneValue
	cells                map[string]map[string]cellColor
	titleProp            string
	note, quickAdd       bool
	fields               []boardField
	colRequired, swimReq bool
	unsupported          string
}

type laneValue struct{ value, label string }

type cellColor struct{ color, label string }

// kanbanSpec reads config entry id. ok is false when there is none.
func kanbanSpec(cfg *v1.Config, id string) (boardSpec, bool) {
	k, ok := cfg.Kanbans[id]
	if !ok {
		return boardSpec{}, false
	}
	s := boardSpec{
		id: id, title: k.Title, entity: k.EntityType, column: k.ColumnProperty, swim: k.SwimlaneProperty,
		titleProp: k.Card.Title, note: k.Card.Style == "note", quickAdd: k.QuickAdd,
		cells: map[string]map[string]cellColor{},
	}
	if s.title == "" {
		s.title = id
	}
	for _, c := range k.Columns {
		s.columns = append(s.columns, laneValue{c.Value, c.Label})
	}
	for _, l := range k.Swimlanes {
		s.swims = append(s.swims, laneValue{l.Value, l.Label})
	}
	for col, row := range k.CellColors {
		s.cells[col] = map[string]cellColor{}
		for lane, c := range row {
			s.cells[col][lane] = cellColor{c.Color, c.Label}
		}
	}
	for _, f := range k.Card.Fields {
		if f.Busy != "" {
			continue
		}
		s.fields = append(s.fields, boardField{property: f.Property, relation: f.Relation, label: f.Label,
			count: f.Display == "count", comments: f.Comments})
	}
	switch {
	case k.ColumnsFrom != nil:
		s.unsupported = "Boards with columns_from"
	case k.Layout != "":
		s.unsupported = "The wall layout"
	case len(k.Filters) > 0:
		s.unsupported = "Boards with static filters"
	case k.ColumnProperty == "":
		s.unsupported = "Boards without a column property"
	}
	return s, true
}

func buildKanban(ctx context.Context, in Input) (Built, error) {
	if in.Config == nil {
		return Built{}, server.ErrNotFound
	}
	spec, ok := kanbanSpec(in.Config, in.Args["id"])
	if !ok {
		return Built{}, server.ErrNotFound
	}
	if spec.unsupported != "" {
		return Built{Page: stubPage(spec.title, spec.unsupported+" are not in the Halyard UI yet")}, nil
	}
	lists, ok := in.Reads.(KanbanReader)
	if !ok {
		return Built{}, server.ErrNotFound
	}
	schema, err := in.Reads.Schema(ctx)
	if err != nil {
		return Built{}, ReadError(err)
	}
	def, ok := schema.Entities[spec.entity]
	if !ok || def.Plural == "" {
		return Built{}, server.ErrNotFound
	}
	colEnum := enumOf(schema, def, spec.column)
	spec.columns, spec.colRequired = lanesOf(spec.columns, colEnum), colEnum.required
	if spec.swim != "" {
		swimEnum := enumOf(schema, def, spec.swim)
		spec.swims, spec.swimReq = lanesOf(spec.swims, swimEnum), swimEnum.required
	}
	perLane := min(perLaneOf(in.Target.Query), laneCap(spec))
	q := boardQuery(spec, in.Target.Query, perLane)
	res, err := lists.List(ctx, def.Plural, q, in.Target.Read)
	if err != nil {
		return Built{}, ReadError(err)
	}
	b := newBoard(spec, def, res, in.Target, perLane)
	b.draw()
	built := Built{Page: b.page}
	if !q.Has("q") && in.Target.Read.AsOf == "" {
		built.Live = []uihost.LiveSub{{Key: boardKey, Path: source.ListPath(def.Plural, q, in.Target.Read)}}
	}
	if in.Target.Read.AsOf == "" {
		built.Submit = boardSubmit{board: b, writes: in.Writes, plural: def.Plural}.submit
	}
	return built, nil
}

// enumInfo is a property's declared values, their labels and whether a
// value is required.
type enumInfo struct {
	values   []string
	labels   map[string]string
	required bool
}

func enumOf(schema *v1.Schema, def v1.EntityType, prop string) enumInfo {
	pd := def.Properties[prop]
	e := enumInfo{values: pd.Values, labels: pd.Labels, required: pd.Required}
	if ct, ok := schema.Types[pd.Type]; ok && len(e.values) == 0 {
		e.values, e.labels = ct.Values, ct.Labels
	}
	return e
}

// lanesOf is the configured lane values, else the property's declared
// values, with an Other lane for an empty value at the end. Labels fall
// back to the declared value labels.
func lanesOf(configured []laneValue, e enumInfo) []laneValue {
	out := slices.Clone(configured)
	if len(out) == 0 {
		for _, v := range e.values {
			out = append(out, laneValue{value: v})
		}
	}
	for i := range out {
		if out[i].label == "" {
			out[i].label = e.labels[out[i].value]
		}
	}
	if !slices.ContainsFunc(out, func(l laneValue) bool { return l.value == otherValue }) {
		out = append(out, laneValue{value: otherValue, label: "Other"})
	}
	return out
}

// laneCap is the largest per-lane size whose group budget still covers
// every lane of spec, so rela returns a group for each one.
func laneCap(spec boardSpec) int {
	n := len(spec.columns)
	if spec.swim != "" {
		n *= len(spec.swims)
	}
	return max(1, min(boardMaxPerLane, boardRowBudget/max(n, 1)))
}

func perLaneOf(q url.Values) int {
	n, err := strconv.Atoi(q.Get("per_group"))
	if err != nil || n <= 0 {
		return boardPerLane
	}
	return min(n, boardMaxPerLane)
}

// boardQuery is the grouped read of the board. It forwards the page's
// `q` and `filter[...]` parameters, which rela checks like any list read.
func boardQuery(spec boardSpec, page url.Values, perLane int) url.Values {
	by := spec.column
	if spec.swim != "" {
		by += "," + spec.swim
	}
	q := url.Values{
		"kanban_id": {spec.id}, "group_by": {by}, "per_group": {strconv.Itoa(perLane)},
		"field_verdicts": {by},
	}
	if v := strings.TrimSpace(page.Get("q")); v != "" {
		q.Set("q", v)
	}
	for k, vs := range page {
		if filterKey.MatchString(k) {
			q[k] = vs
		}
	}
	if spec.hasComments() {
		q.Set("comment_counts", "true")
	}
	return q
}

// titleOr is the property a quick add writes the title to: the card's
// title property, else the type's primary property.
func (s boardSpec) titleOr(def v1.EntityType) string {
	if s.titleProp != "" {
		return s.titleProp
	}
	return def.Primary
}

func (s boardSpec) hasComments() bool {
	return slices.ContainsFunc(s.fields, func(f boardField) bool { return f.comments })
}

// lane is one cell of the board: a column value and a swimlane value.
type lane struct {
	id        string
	col, swim int
	total     int
	rows      []*v1.Entity
}

// board is a board build: the lanes, the rows and what each row may do.
// partial is set when rela returned fewer groups than matched, so a lane
// without a group has an unknown count rather than none.
type board struct {
	spec    boardSpec
	def     v1.EntityType
	res     *v1.ListResponse
	target  Target
	perLane int
	lanes   []*lane
	byValue map[[2]string]*lane
	rows    map[string]*v1.Entity
	tokens  map[string]map[string]string
	drops   map[string][]string
	create  bool
	page    *halyard.Page
	partial bool
	seen    map[*lane]bool
	classes map[string]string
}

func newBoard(spec boardSpec, def v1.EntityType, res *v1.ListResponse, t Target, perLane int) *board {
	b := &board{
		spec: spec, def: def, res: res, target: t, perLane: perLane,
		byValue: map[[2]string]*lane{}, rows: map[string]*v1.Entity{},
		tokens: map[string]map[string]string{}, drops: map[string][]string{},
		create:  res.Actions["create"] && spec.quickAdd && t.Read.AsOf == "" && spec.titleOr(def) != "",
		partial: res.Meta.GroupsTruncated, seen: map[*lane]bool{}, classes: map[string]string{},
	}
	swims := spec.swims
	if spec.swim == "" {
		swims = []laneValue{{}}
	}
	for si := range swims {
		for ci := range spec.columns {
			l := &lane{id: laneID(spec.swim != "", swims[si].value, spec.columns[ci].value), col: ci, swim: si}
			b.lanes = append(b.lanes, l)
			b.byValue[[2]string{spec.columns[ci].value, swims[si].value}] = l
		}
	}
	byID := map[string]*v1.Entity{}
	for i := range res.Data {
		byID[res.Data[i].ID] = &res.Data[i]
	}
	for _, g := range res.Meta.Groups {
		l := b.laneFor(keyOf(g.Key, spec.column), keyOf(g.Key, spec.swim))
		l.total += g.Total
		b.seen[l] = true
		for _, id := range g.IDs {
			if e := byID[id]; e != nil {
				l.rows = append(l.rows, e)
				b.rows[id] = e
			}
		}
	}
	return b
}

// laneID names a lane by its values, so an id names the same cell after a
// config change.
// laneFor is the lane of a group's values. A value without a lane of its
// own, such as one left out of `columns:`, falls into the Other lane, so
// every row rela returns is on the board.
func (b *board) laneFor(col, swim string) *lane {
	if b.spec.swim != "" && !slices.ContainsFunc(b.spec.swims, func(v laneValue) bool { return v.value == swim }) {
		swim = otherValue
	}
	if l := b.byValue[[2]string{col, swim}]; l != nil {
		return l
	}
	return b.byValue[[2]string{otherValue, swim}]
}

func laneID(swim bool, swimValue, colValue string) string {
	if swim {
		return "lane:" + url.QueryEscape(swimValue) + ":" + url.QueryEscape(colValue)
	}
	return "lane:" + url.QueryEscape(colValue)
}

func keyOf(key map[string]*string, prop string) string {
	if prop == "" {
		return ""
	}
	if v := key[prop]; v != nil {
		return *v
	}
	return otherValue
}

func (b *board) swimValues() []laneValue {
	if b.spec.swim == "" {
		return []laneValue{{}}
	}
	return b.spec.swims
}

func (b *board) draw() {
	p := &halyard.Page{Title: b.spec.title, Lens: vocab.TypeBoardV1, Classes: map[string]halyard.Class{}}
	b.page = p
	root := &halyard.Node{}
	swims := b.swimValues()
	more := false
	for si, sv := range swims {
		parent := root
		if b.spec.swim != "" {
			parent = &halyard.Node{Markup: &halyard.Markup{
				ID: fmt.Sprintf("group:%d", si), Kind: vocab.TypeGroupV1, Label: labelOf(sv),
				Axis: vocab.AxisRow,
			}}
			root.Children = append(root.Children, parent)
		}
		for _, cv := range b.spec.columns {
			l := b.byValue[[2]string{cv.value, sv.value}]
			more = more || l.total > len(l.rows)
			parent.Children = append(parent.Children, b.laneNode(l, cv, sv))
		}
		if parent.Markup != nil {
			parent.Markup.Props = vocab.GroupV1{Count: -1, Tone: vocab.ToneNeutral}.Encode()
		}
	}
	p.Blocks, p.Markup = halyard.Flatten(root)
	if p.Blocks == nil {
		p.Blocks = []halyard.Block{}
	}
	b.actions(more)
}

func (b *board) laneNode(l *lane, cv, sv laneValue) *halyard.Node {
	m := halyard.Markup{
		ID: l.id, Kind: vocab.TypeLaneV1, Label: labelOf(cv), Axis: vocab.AxisColumn,
		Props: vocab.LaneV1{Count: b.count(l), Tone: vocab.ToneNeutral}.Encode(),
	}
	if c, ok := b.spec.cells[cv.value][sv.value]; ok && b.spec.swim != "" {
		shade := vocab.ShadeV1{Tone: cellTone(c.color)}
		m.Decor = []halyard.Decoration{{Name: vocab.TypeShadeV1, Props: shade.Encode()}}
		if c.label != "" {
			m.Label += " (" + c.label + ")"
		}
	}
	n := &halyard.Node{Markup: &m}
	for _, e := range l.rows {
		n.Children = append(n.Children, &halyard.Node{Block: b.card(e, l)})
	}
	return n
}

// count is l's total, or -1 when rela left its group out.
func (b *board) count(l *lane) int64 {
	if b.partial && !b.seen[l] {
		return -1
	}
	return int64(l.total)
}

func labelOf(v laneValue) string {
	if v.label != "" {
		return v.label
	}
	if v.value == otherValue {
		return "Other"
	}
	return v.value
}

// cellTone maps a cell color of the config to a vocabulary tone.
func cellTone(color string) string {
	switch color {
	case "success":
		return vocab.ToneDone
	case "warning", "error":
		return vocab.ToneAttention
	case "info":
		return vocab.ToneActive
	case "new":
		return vocab.ToneWaiting
	}
	return vocab.ToneNeutral
}

func (b *board) card(e *v1.Entity, l *lane) *halyard.Block {
	props := vocab.CardV1{
		Badges: []string{}, Fields: b.cardFields(e), Tone: vocab.ToneNeutral,
		Category: &vocab.Category{Axis: b.spec.column, Value: b.spec.columns[l.col].value},
	}
	if !b.spec.note {
		props.Key = e.ID
	}
	block := &halyard.Block{ID: e.ID, Type: vocab.TypeCardV1, Label: b.cardTitle(e), Props: props.Encode()}
	if e.Versions != nil {
		block.V = e.Versions.Properties
		b.tokens[e.ID] = e.Versions.Properties
	}
	if b.target.Read.AsOf != "" {
		return block
	}
	drops := b.dropsOf(e, l)
	b.drops[e.ID] = drops
	block.Class = b.classFor(drops)
	return block
}

func (b *board) cardTitle(e *v1.Entity) string {
	if b.spec.titleProp != "" {
		if s := valueText(e.Properties[b.spec.titleProp]); s != "" {
			return s
		}
	}
	if e.Title != "" {
		return e.Title
	}
	return e.ID
}

func (b *board) cardFields(e *v1.Entity) []baseline.Field {
	out := []baseline.Field{}
	for _, f := range b.spec.fields {
		label, value := f.label, ""
		switch {
		case f.comments:
			if e.CommentCount != nil && *e.CommentCount > 0 {
				value = strconv.Itoa(*e.CommentCount)
			}
			label = orDefault(label, "Comments")
		case f.relation != "" && f.count:
			if n := len(e.Relations[f.relation]); n > 0 {
				value = strconv.Itoa(n)
			}
			label = orDefault(label, f.relation)
		case f.relation != "" && f.property == "":
			value = strings.Join(e.Relations[f.relation], ", ")
			label = orDefault(label, f.relation)
		case f.property != "" && f.relation == "":
			value = valueText(e.Properties[f.property])
			label = orDefault(label, f.property)
		}
		if value != "" {
			out = append(out, baseline.Field{Label: label, Value: value})
		}
	}
	return out
}

func orDefault(s, d string) string {
	if s != "" {
		return s
	}
	return d
}

// dropsOf is the lanes e may move to from l: none without update, and per
// moved property only the values the property's write and transition
// verdicts allow.
func (b *board) dropsOf(e *v1.Entity, from *lane) []string {
	if !e.Actions["update"] {
		return nil
	}
	colOK := allowedValues(e, b.spec.column, b.spec.colRequired)
	swimOK := allowedValues(e, b.spec.swim, b.spec.swimReq)
	swims := b.swimValues()
	var out []string
	for _, l := range b.lanes {
		if l == from {
			continue
		}
		if l.col != from.col && !colOK(b.spec.columns[l.col].value) {
			continue
		}
		if l.swim != from.swim && !swimOK(swims[l.swim].value) {
			continue
		}
		out = append(out, l.id)
	}
	return out
}

// allowedValues reports which values prop of e may be set to: none when
// the field is not writable, the allowed transitions when prop is a state
// machine, else any. The empty value unsets prop, so a required prop
// never allows it.
func allowedValues(e *v1.Entity, prop string, required bool) func(string) bool {
	if prop == "" {
		return func(string) bool { return false }
	}
	inner := allowedSet(e, prop)
	return func(v string) bool { return (v != otherValue || !required) && inner(v) }
}

func allowedSet(e *v1.Entity, prop string) func(string) bool {
	if e.FieldAffordances != nil {
		if f, ok := (*e.FieldAffordances)[prop]; ok && f.Writable != nil && !*f.Writable {
			return func(string) bool { return false }
		}
	}
	if e.Transitions != nil {
		if ts, ok := (*e.Transitions)[prop]; ok {
			return func(v string) bool {
				return slices.ContainsFunc(ts, func(t v1.Transition) bool { return t.To == v && t.Allowed })
			}
		}
	}
	return func(string) bool { return true }
}

// classFor returns the id of the page class whose drops are drops, adding
// the class when new. No drops is no class.
func (b *board) classFor(drops []string) string {
	if len(drops) == 0 {
		return ""
	}
	key := strings.Join(drops, "\x00")
	if id, ok := b.classes[key]; ok {
		return id
	}
	id := "c" + strconv.Itoa(len(b.classes)+1)
	b.classes[key] = id
	b.page.Classes[id] = halyard.Class{Drop: drops}
	return id
}

func (b *board) actions(more bool) {
	p := b.page
	p.Actions = append(p.Actions, halyard.Action{
		ID: "open", Label: "Open", Key: "o", To: EntryPath("entity", b.spec.entity) + "/{id}",
		Scope: halyard.Scope{Level: halyard.LevelBlock, Target: selector("type", vocab.TypeCardV1)},
	})
	if b.target.Read.AsOf != "" {
		b.moreAction(more)
		return
	}
	touches := []string{b.spec.column}
	if b.spec.swim != "" {
		touches = append(touches, b.spec.swim)
	}
	p.Actions = append(p.Actions, halyard.Action{
		ID: "move", Label: "Move", Help: "Move to another lane", Weight: "main", Key: "m", Submit: true,
		Optimistic: "move", Touches: touches,
		Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureDrop,
			Target: selector("kind", vocab.TypeLaneV1)},
	})
	if b.create {
		p.Actions = append(p.Actions, halyard.Action{
			ID: "add", Label: "Add card", Help: "Create a card in this lane", Key: "a", Submit: true,
			Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: selector("kind", vocab.TypeLaneV1)},
			Form:  []halyard.Input{{Name: "title", Label: "Title", Type: "text", Required: true}},
		})
	}
	b.moreAction(more)
}

func (b *board) moreAction(more bool) {
	limit := laneCap(b.spec)
	if !more || b.perLane >= limit {
		return
	}
	q := url.Values{}
	maps.Copy(q, b.target.Query)
	q.Set("per_group", strconv.Itoa(min(b.perLane*2, limit)))
	b.page.Actions = append(b.page.Actions, halyard.Action{
		ID: "more", Label: "Show more", Key: "+", To: EntryPath("kanban", b.spec.id) + "?" + q.Encode(),
		Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: selector("kind", vocab.TypeLaneV1)},
	})
}

func selector(k, v string) *halyard.Target {
	return &halyard.Target{Selector: map[string]string{k: v}}
}

// boardSubmit performs the move and add actions of one built board.
type boardSubmit struct {
	board  *board
	writes Writer
	plural string
}

func (bs boardSubmit) submit(ctx context.Context, a *halyard.Action, s *halyard.Submit) (*halyard.Outcome, error) {
	switch a.ID {
	case "move":
		return bs.move(ctx, s)
	case "add":
		return bs.add(ctx, s)
	}
	return nil, fmt.Errorf("pages: board has no handler for action %q", a.ID)
}

func (bs boardSubmit) laneByID(id string) *lane {
	for _, l := range bs.board.lanes {
		if l.id == id {
			return l
		}
	}
	return nil
}

func (bs boardSubmit) move(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	b := bs.board
	e, to := b.rows[s.Subject], bs.laneByID(s.Target)
	if e == nil || to == nil || !slices.Contains(b.drops[s.Subject], s.Target) {
		return Refused(halyard.Problem{Code: halyard.CodeConflict, Subject: s.Subject,
			Detail: "This card cannot move to that lane."}), nil
	}
	swims := b.swimValues()
	props := map[string]string{}
	if v := b.spec.columns[to.col].value; valueText(e.Properties[b.spec.column]) != v {
		props[b.spec.column] = v
	}
	if b.spec.swim != "" {
		if v := swims[to.swim].value; valueText(e.Properties[b.spec.swim]) != v {
			props[b.spec.swim] = v
		}
	}
	if len(props) == 0 {
		return Stored(s.Subject, nil), nil
	}
	pre, refused := preconditions(b.tokens[s.Subject], props, s)
	if refused != nil {
		return refused, nil
	}
	got, err := bs.writes.PatchEntity(ctx, bs.plural, s.Subject, splitUnset(source.Patch{
		Properties: props, Preconditions: pre, Read: source.Read{World: b.target.Read.World},
	}))
	if err != nil {
		return WriteOutcome(s.Subject, err)
	}
	return Stored(s.Subject, got.Warnings), nil
}

// splitUnset moves the properties set to the Other lane's empty value
// from p.Properties to p.Unset, so the move removes them.
func splitUnset(p source.Patch) source.Patch {
	for name, v := range p.Properties {
		if v == otherValue {
			p.Unset = append(p.Unset, name)
			delete(p.Properties, name)
		}
	}
	slices.Sort(p.Unset)
	return p
}

// preconditions are the tokens s sent for the properties written. A
// property the build saw a token for that s does not send is refused as
// stale, so a client cannot skip the check.
func preconditions(
	seen map[string]string, props map[string]string, s *halyard.Submit,
) (map[string]string, *halyard.Outcome) {
	pre := map[string]string{}
	for name := range props {
		t, sent := s.Preconditions[name]
		if seen[name] != "" && (!sent || t == "") {
			return nil, Refused(halyard.Problem{Code: halyard.CodeStale, Path: "/fields/" + name, Subject: s.Subject,
				Detail: "The submit lacks the version you saw. Reload the page and try again."})
		}
		if sent {
			pre[name] = t
		}
	}
	return pre, nil
}

func (bs boardSubmit) add(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	b := bs.board
	creator, ok := bs.writes.(KanbanWriter)
	l := bs.laneByID(s.Subject)
	if !ok || l == nil || !b.create {
		return Refused(halyard.Problem{Code: halyard.CodeInvalid, Subject: s.Subject, Detail: "Not a lane."}), nil
	}
	title, _ := s.Values["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return Refused(halyard.Problem{Code: halyard.CodeInvalid, Path: "/fields/title", Subject: s.Subject,
			Detail: "A title is required."}), nil
	}
	props := map[string]string{b.spec.titleOr(b.def): title}
	if v := b.spec.columns[l.col].value; v != otherValue {
		props[b.spec.column] = v
	}
	if b.spec.swim != "" {
		if v := b.swimValues()[l.swim].value; v != otherValue {
			props[b.spec.swim] = v
		}
	}
	e, err := creator.CreateEntity(ctx, bs.plural, source.Create{
		Properties: props, Read: source.Read{World: b.target.Read.World},
	})
	if err != nil {
		return WriteOutcome(s.Subject, err)
	}
	out := Stored(e.ID, e.Warnings)
	out.Focus = e.ID
	return out, nil
}
