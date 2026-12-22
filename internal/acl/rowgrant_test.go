package acl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/readtime"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// compileRowTest is a small stand-in for the wiring site's compiler: an AND
// of `entity.p == 'v'` and `entity.p >= today()`.
func compileRowTest(_, source string) (*GrantCondition, error) {
	cond := &GrantCondition{}
	for part := range strings.SplitSeq(source, " and ") {
		part = strings.TrimPrefix(strings.TrimSpace(part), "entity.")
		if prop, ok := strings.CutSuffix(part, " >= today()"); ok {
			cond.Terms = append(cond.Terms, GrantTerm{Property: prop, Op: GrantGE, Operand: OperandToday, Date: true})
			continue
		}
		prop, value, ok := strings.Cut(part, " == ")
		if !ok {
			return nil, fmt.Errorf("cannot compile %q", source)
		}
		cond.Terms = append(cond.Terms, GrantTerm{Property: prop, Op: GrantEq, Literal: strings.Trim(value, "'")})
	}
	return cond, nil
}

// loadRowPolicy parses and validates src and compiles its conditions.
func loadRowPolicy(src string) (*Policy, error) {
	var p Policy
	if err := yaml.Unmarshal([]byte(src), &p); err != nil {
		return nil, err
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if err := CompileRowConditions(&p, compileRowTest); err != nil {
		return nil, err
	}
	return &p, nil
}

func TestRowGrants_Load(t *testing.T) {
	tests := []struct{ name, role, wantErr string }{
		{"conditional read", `read: [{type: doc, when: "entity.privacy == 'team'"}]`, ""},
		{"mixed list", `read: [note, {type: doc, when: "entity.privacy == 'team'"}]`, ""},
		{"two conditions on one type add up",
			`read: [{type: doc, when: "entity.privacy == 'team'"}, {type: doc, when: "entity.privacy == 'all'"}]`, ""},
		{"named face", `read: [{type: doc@draft, when: "entity.privacy == 'team'"}]`, ""},
		{"update under a plain read",
			`{read: [doc], update: [{type: doc, when: "entity.status == 'draft'"}]}`, ""},
		{"misspelled when", `read: [{type: doc, cond: "entity.privacy == 'team'"}]`, `unknown key "cond"`},
		{"no when", `read: [{type: doc}]`, "has no `when:`"},
		{"blank when", `read: [{type: doc, when: " "}]`, "has no `when:`"},
		{"no type", `read: [{when: "entity.privacy == 'team'"}]`, "names no type"},
		{"unknown role key", `{read: [doc], rows: {}}`, `unknown key "rows"`},
		{"misspelled role key", `{read: [doc], visble: {doc: []}}`, `unknown key "visble"`},
		{"wildcard", `read: [{type: "*", when: "entity.privacy == 'team'"}]`, "cannot carry a `when:`"},
		{"world", `read: [{type: "world:draft", when: "entity.privacy == 'team'"}]`, "names a world"},
		{"managed type", `read: [{type: _flow_run, when: "entity.privacy == 'team'"}]`, "reserved for rela"},
		{"create takes no condition", `{create: [{type: doc, when: "entity.privacy == 'team'"}]}`, "cannot unmarshal"},
		{"plain twin", `read: [doc, {type: doc, when: "entity.privacy == 'team'"}]`, "grants the same rows"},
		{"wildcard twin", `read: ["*", {type: doc, when: "entity.privacy == 'team'"}]`, "grants the same rows"},
		{"bare read beside a conditional face",
			`read: [doc, {type: doc@draft, when: "entity.privacy == 'team'"}]`, "grants the same rows"},
		{"update twin", `{read: [doc], update: [doc, {type: doc, when: "entity.status == 'draft'"}]}`, "grants the same rows"},
		{"update twin under a conditional read",
			`{read: [{type: doc, when: "entity.privacy == 'team'"}], ` +
				`update: [doc, {type: doc, when: "entity.status == 'draft'"}]}`, "grants the same rows"},
		{"wildcard write beside a conditional read",
			`{read: [note, {type: doc, when: "entity.privacy == 'team'"}], update: ["*"]}`, "name the types it writes"},
		{"update without a read", `update: [{type: doc, when: "entity.status == 'draft'"}]`, "not covered by a read entry"},
		{"update of a face the role does not read",
			`{read: [doc@published], update: [{type: doc@draft, when: "entity.status == 'draft'"}]}`,
			"not covered by a read entry"},
		{"condition the compiler refuses", `read: [{type: doc, when: "entity.privacy ~= 'team'"}]`, "cannot compile"},
		{"property the role's visible block hides",
			`{read: [{type: doc, when: "entity.privacy == 'team'"}], visible: {doc: [{field: title}]}}`,
			"would reveal the value"},
		{"property the role shows on some rows",
			`{read: [{type: doc, when: "entity.privacy == 'team'"}], visible: {doc: [{field: privacy, when: "x"}]}}`,
			"would reveal the value"},
		{"property the role shows",
			`{read: [{type: doc, when: "entity.privacy == 'team'"}], visible: {doc: [{field: privacy}]}}`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadRowPolicy("roles:\n  r: " + wrapFlow(tc.role) + "\n")
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

// TestRowGrants_LoadResolvesMergeKeys pins that a key merged from an anchor is
// read and checked like one written in place.
func TestRowGrants_LoadResolvesMergeKeys(t *testing.T) {
	const base = `roles:
  base: &base {read: [{type: doc, when: "entity.privacy == 'team'"}], create: [doc]}
  r: {<<: *base, create: [note]}
`
	p, err := loadRowPolicy(base)
	require.NoError(t, err)
	require.True(t, p.Roles["r"].ReadsConditionally("doc"))
	require.Equal(t, []string{"note"}, p.Roles["r"].Create, "the role's own key wins")

	_, err = loadRowPolicy("x: &x {raed: [doc]}\nroles:\n  r: {<<: [*x], create: [note]}\n")
	require.ErrorContains(t, err, `unknown key "raed"`)
}

// wrapFlow makes a single-key role body a flow mapping.
func wrapFlow(body string) string {
	if strings.HasPrefix(body, "{") {
		return body
	}
	return "{" + body + "}"
}

// TestRowGrants_PlainListsHoldNoCondition pins that code reading only the
// verb lists denies, and that loading twice changes nothing.
func TestRowGrants_PlainListsHoldNoCondition(t *testing.T) {
	p, err := loadRowPolicy(rowPolicy)
	require.NoError(t, err)
	role := p.Roles["member"]
	require.False(t, GrantsRead(role, "doc"))
	require.False(t, GrantsVerb(role, OpUpdate, "doc"))
	require.False(t, GrantsVerb(role, OpDelete, "doc"))
	require.True(t, GrantsVerb(role, OpCreate, "doc"))
	require.True(t, role.IsPrivileged())
	rows := len(role.Rows)
	require.NoError(t, p.Validate())
	require.Len(t, p.Roles["member"].Rows, rows)
	widest := role.Widest()
	require.True(t, GrantsRead(widest, "doc"))
	require.True(t, GrantsVerb(widest, OpDelete, "doc"))
}

func TestRowGrants_NewDeclarativeNeedsCompiledConditions(t *testing.T) {
	var p Policy
	require.NoError(t, yaml.Unmarshal([]byte(rowPolicy), &p))
	_, err := NewDeclarative(&p, NullGraph{}, NullGraphQueryer{})
	require.ErrorContains(t, err, "was not compiled")
}

// rowPolicy: a member reads team docs, changes them while they are drafts,
// and may delete or rename what it reads. An owner edge gives full access.
const rowPolicy = `
roles:
  member:
    create: [doc]
    read:
      - {type: doc, when: "entity.privacy == 'team'"}
    update:
      - {type: doc, when: "entity.status == 'draft'"}
    delete: [doc]
    rename: [doc]
    permissions: [tag-docs]
  owner:
    read: [doc]
    update: [doc]
    delete: [doc]
assignments: {mia: member, olga: member}
role_relations:
  owns: {confers: owner}
`

func newRowWorld(t *testing.T, src string) (*Declarative, *countingFaceMatcher) {
	t.Helper()
	ctx := context.Background()
	st := memstore.New()
	for id, props := range map[string]map[string]any{
		"D-draft":   {"privacy": "team", "status": "draft"},
		"D-final":   {"privacy": "team", "status": "final"},
		"D-private": {"privacy": "private", "status": "draft"},
		"D-unset":   {"status": "draft"},
	} {
		require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: id, Type: "doc", Properties: props}))
	}
	team := map[string]any{"privacy": "team"}
	require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: "N-team", Type: "note", Properties: team}))
	require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: "P-team", Type: "page", Face: "draft", Properties: team}))
	for _, id := range []string{"mia", "olga"} {
		require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: id, Type: "user"}))
	}
	_, err := st.CreateRelation(ctx, entity.RelationKey{From: "olga", Type: "owns", To: "D-private"}, nil)
	require.NoError(t, err)
	p, err := loadRowPolicy(src)
	require.NoError(t, err)
	fm := &countingFaceMatcher{GraphQueryer: st}
	d, err := NewDeclarative(p, aclstore.MustNewGraph(st), fm)
	require.NoError(t, err)
	return d, fm
}

// countingFaceMatcher counts the batch reads, and fails them when err is set.
type countingFaceMatcher struct {
	store.GraphQueryer
	batches int
	err     error
}

func (c *countingFaceMatcher) MatchingFacesBatch(
	ctx context.Context, probes []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	c.batches++
	if c.err != nil {
		return nil, c.err
	}
	return c.GraphQueryer.MatchingFacesBatch(ctx, probes)
}

func rowRequest(t *testing.T, d *Declarative, user string) (context.Context, *Request) {
	t.Helper()
	ctx := principal.With(context.Background(), principal.Principal{User: user, Tool: "test"})
	ctx = readtime.With(ctx, time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC))
	who := principal.From(ctx)
	r, err := OpenRequest(ctx, d, who)
	require.NoError(t, err)
	return ctx, r
}

func TestRowGrants_ReadAndWrite(t *testing.T) {
	d, _ := newRowWorld(t, rowPolicy)
	type row struct {
		id                           string
		read, update, remove, rename bool
	}
	for user, rows := range map[string][]row{
		"mia": {
			{"D-draft", true, true, true, true},
			{"D-final", true, false, true, true},
			{"D-private", false, false, false, false},
			{"D-unset", false, false, false, false},
			{"D-missing", false, false, false, false},
		},
		"olga": {
			{"D-draft", true, true, true, true},
			{"D-private", true, true, true, false},
			{"D-unset", false, false, false, false},
		},
	} {
		for _, want := range rows {
			t.Run(user+"/"+want.id, func(t *testing.T) {
				ctx, r := rowRequest(t, d, user)
				got, err := r.PermitsRead(ctx, "doc", want.id)
				require.NoError(t, err)
				require.Equal(t, want.read, got, "read")
				allows := func(op Op, s Subject) bool {
					return r.AuthorizeWrite(ctx, WriteRequest{Op: op, Subject: s}).Allow
				}
				require.Equal(t, want.update, allows(OpUpdate, NewEntitySubject("doc", want.id, "")), "update")
				require.Equal(t, want.remove, allows(OpDelete, NewEntitySubject("doc", want.id, "")), "delete")
				require.Equal(t, want.rename, allows(OpRename, NewFamilySubject("doc", want.id)), "rename")
			})
		}
	}
}

// TestRowGrants_EntryGrantsOnlyWhatItNames pins that an entry of a role that
// reads under a condition grants its own verb, type and face only. The
// condition holds on every row the cases address, so a refusal can only come
// from the verb, the type or the face.
func TestRowGrants_EntryGrantsOnlyWhatItNames(t *testing.T) {
	const conditional = `{type: doc, when: "entity.privacy == 'team'"}, ` +
		`{type: note, when: "entity.privacy == 'team'"}, {type: page, when: "entity.privacy == 'team'"}`
	doc := NewEntitySubject("doc", "D-draft", "")
	note := NewEntitySubject("note", "N-team", "")
	pageDraft := NewEntitySubject("page", "P-team", "draft")
	pageFamily := NewFamilySubject("page", "P-team")
	tests := []struct {
		name, read, entry string
		op                Op
		subject           Subject
		want              bool
	}{
		{"update on its own type", conditional, `update: [doc]`, OpUpdate, doc, true},
		{"update on another type", conditional, `update: [doc]`, OpUpdate, note, false},
		{"update on the other type by its own entry", conditional, `update: [note]`, OpUpdate, note, true},
		{"bare update on a named face", conditional, `update: [page]`, OpUpdate, pageDraft, false},
		{"bare conditional update on a named face", conditional,
			`update: [{type: page, when: "entity.privacy == 'team'"}]`, OpUpdate, pageDraft, false},
		{"bare conditional update on a named face under a plain read", `page`,
			`update: [{type: page, when: "entity.privacy == 'team'"}]`, OpUpdate, pageDraft, false},
		{"update on the face it names", conditional, `update: [page@draft]`, OpUpdate, pageDraft, true},
		{"update on another face than it names", conditional, `update: [page@published]`, OpUpdate, pageDraft, false},
		{"rename by a rename entry", conditional, `rename: [page]`, OpRename, pageFamily, true},
		{"rename by a rename entry of another type", conditional, `rename: [note]`, OpRename, pageFamily, false},
		{"rename by a read entry", conditional, `create: [page@draft]`, OpRename, pageFamily, false},
		{"rename by an update entry on the face", conditional, `update: [page@draft]`, OpRename, pageFamily, false},
		{"rename by a delete entry on the face", conditional, `delete: [page@draft]`, OpRename, pageFamily, false},
		{"rename without a face by an update entry", conditional, `update: [doc]`, OpRename, doc, true},
		{"convert by a convert entry", conditional, `convert: [page]`, OpConvert, pageFamily, true},
		{"convert by an update entry on the face", conditional, `update: [page@draft]`, OpConvert, pageFamily, false},
		{"convert by a rename entry", conditional, `rename: [page]`, OpConvert, pageFamily, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			role := "read: [" + tc.read + "], " + tc.entry
			d, _ := newRowWorld(t, "roles:\n  member: {"+role+"}\nassignments: {mia: member}\n")
			ctx, r := rowRequest(t, d, "mia")
			got := r.AuthorizeWrite(ctx, WriteRequest{Op: tc.op, Subject: tc.subject})
			require.Equal(t, tc.want, got.Allow, got.Reason)
		})
	}
}

// TestRowGrants_Relations pins the rule of RowRoles.allowsEdge: the global
// role must allow the verb, and some role of the principal the source row.
func TestRowGrants_Relations(t *testing.T) {
	d, _ := newRowWorld(t, rowPolicy)
	tests := []struct {
		name, user, from string
		op               Op
		want             bool
	}{
		{"link from a draft", "mia", "D-draft", OpCreate, true},
		{"link from a row the role may not update", "mia", "D-final", OpCreate, false},
		{"link from a hidden row", "mia", "D-private", OpCreate, false},
		{"link from an entity that is not stored yet", "mia", "D-new", OpCreate, true},
		{"the owner links a private row", "olga", "D-private", OpCreate, true},
		{"the owner unlinks a private row", "olga", "D-private", OpDelete, true},
		{"link from an entity without an id", "mia", "", OpCreate, true},
		{"unlink without an id", "mia", "", OpDelete, false},
		{"unlink from a hidden row", "mia", "D-private", OpDelete, false},
		{"unlink from a row that is not stored", "mia", "D-new", OpDelete, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, r := rowRequest(t, d, tc.user)
			got := r.AuthorizeWrite(ctx, WriteRequest{Op: tc.op, Subject: RelationSubject{
				Type: "refs", FromType: "doc", FromID: tc.from,
			}})
			require.Equal(t, tc.want, got.Allow, got.Reason)
		})
	}
}

func TestRowGrants_PermissionNeedsAReadableRow(t *testing.T) {
	d, _ := newRowWorld(t, rowPolicy)
	ctx, r := rowRequest(t, d, "mia")
	require.True(t, r.HoldsPermissionForEntity(ctx, "D-draft", "tag-docs"))
	require.False(t, r.HoldsPermissionForEntity(ctx, "D-private", "tag-docs"))
	require.True(t, r.HoldsPermissionForEntity(ctx, "mia", "tag-docs"), "another type keeps the role")
}

// TestRowGrants_StoreFailureDenies pins that a failed read of the conditions
// grants nothing.
func TestRowGrants_StoreFailureDenies(t *testing.T) {
	d, fm := newRowWorld(t, rowPolicy)
	ctx, r := rowRequest(t, d, "mia")
	fm.err = errors.New("store down")
	subject := NewEntitySubject("doc", "D-draft", "")
	require.False(t, r.AuthorizeWrite(ctx, WriteRequest{Op: OpUpdate, Subject: subject}).Allow)
	require.False(t, r.HoldsPermissionForEntity(ctx, "D-draft", "tag-docs"))
}

// TestRowGrants_Prime pins that a primed page costs one condition read, that
// a write hides the prime, and that a type without conditions costs none.
func TestRowGrants_Prime(t *testing.T) {
	d, fm := newRowWorld(t, rowPolicy)
	ctx, r := rowRequest(t, d, "mia")
	ctx = WithRequest(ctx, r)
	ids := []string{"D-draft", "D-final", "D-private", "D-unset"}
	primed := PrimeLocalRoles(ctx, ids)
	require.Equal(t, 1, fm.batches)
	for _, id := range ids {
		rows := RolesOnRow(primed, r, "doc", id)
		require.Equal(t, id == "D-draft", rows.Grants("member", VerbUpdate, ""), id)
	}
	require.Equal(t, 1, fm.batches)
	RolesOnRow(WithoutLocalRolePrime(primed), r, "doc", "D-draft")
	require.Equal(t, 2, fm.batches)
	RolesOnRow(ctx, r, "user", "mia")
	require.Equal(t, 2, fm.batches)
}

// TestRowGrants_Ceiling pins that a conditional grant is narrowed by the
// client ceiling like a plain one.
func TestRowGrants_Ceiling(t *testing.T) {
	d, _ := newRowWorld(t, rowPolicy+`
client_baselines:
  app: {applies_to: [app], deny_update: [doc]}
  blind: {applies_to: [blind], deny_read: [doc]}
`)
	open := func(kind string) (context.Context, *Request) {
		p := principal.VerifiedFrom("mia", "test", principal.Claims{PrincipalType: kind})
		ctx := readtime.With(principal.With(context.Background(), p), time.Now())
		r, err := OpenRequest(ctx, d, p)
		require.NoError(t, err)
		return ctx, r
	}
	subject := NewEntitySubject("doc", "D-draft", "")
	ctx, r := open("app")
	require.False(t, r.AuthorizeWrite(ctx, WriteRequest{Op: OpUpdate, Subject: subject}).Allow)
	require.True(t, r.AuthorizeWrite(ctx, WriteRequest{Op: OpDelete, Subject: subject}).Allow)
	ctx, r = open("blind")
	require.True(t, r.ReadQuery(ctx, "doc").DenyAll)
	require.False(t, r.HoldsPermissionForEntity(ctx, "D-draft", "tag-docs"),
		"a ceiling that denies the read must not make the role look unconditional")
	require.True(t, RolesOnRow(ctx, r, "doc", "D-draft").Withholds("member", VerbRead, ""))
}

// TestGateTraversal_ReachesWhatAListShows pins that a traversal into a type
// reaches exactly the entities a list of the type shows the same user, in the
// same world, for every kind of read grant (TKT-ZG35Z05).
func TestGateTraversal_ReachesWhatAListShows(t *testing.T) {
	const src = `
roles:
  team:
    read:
      - {type: doc, when: "entity.privacy == 'team'"}
  published: {read: ["doc@published"]}
  drafts: {read: ["doc@draft"]}
  final:
    read:
      - {type: "doc@draft", when: "entity.status == 'final'"}
  mixed:
    read:
      - doc@published
      - {type: "doc@draft", when: "entity.privacy == 'team'"}
  full: {read: [doc]}
assignments: {tim: team, pat: published, dot: drafts, fay: final, ann: full, mix: mixed}
role_relations:
  owns: {confers: full}
  reviews: {confers: drafts}
client_baselines:
  app: {applies_to: [app], deny_update: [doc]}
`
	ctx := context.Background()
	st := memstore.New()
	add := func(id, typ string, face entity.Face, props map[string]any) {
		require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: id, Type: typ, Face: face, Properties: props}))
	}
	docs := map[string][2]map[string]any{
		"D-1": {{"privacy": "team", "status": "final"}, {"privacy": "private"}},
		"D-2": {{"privacy": "private", "status": "draft"}, {"privacy": "team"}},
		"D-3": {{"privacy": "private", "status": "final"}, nil},
		"D-4": {nil, {"privacy": "private"}},
	}
	for id, faces := range docs {
		for i, face := range []entity.Face{"draft", "published"} {
			if faces[i] != nil {
				add(id, "doc", face, faces[i])
			}
		}
		add("T-"+id, "task", "", nil)
		_, err := st.CreateRelation(ctx, entity.RelationKey{From: "T-" + id, Type: "about", To: id}, nil)
		require.NoError(t, err)
	}
	users := []string{"tim", "pat", "dot", "fay", "ann", "mix", "olga", "rex", "both", "bob"}
	for _, id := range users {
		add(id, "user", "", nil)
	}
	for _, k := range []entity.RelationKey{
		{From: "olga", Type: "owns", To: "D-4"}, {From: "rex", Type: "reviews", To: "D-2"},
		{From: "both", Type: "owns", To: "D-1"}, {From: "both", Type: "reviews", To: "D-3"},
		{From: "pat", Type: "reviews", To: "D-3"},
	} {
		_, err := st.CreateRelation(ctx, k, nil)
		require.NoError(t, err)
	}
	p, err := loadRowPolicy(src)
	require.NoError(t, err)
	d, err := NewDeclarative(p, aclstore.MustNewGraph(st), st)
	require.NoError(t, err)

	chain := func(faces ...entity.Face) store.WorldScope {
		return store.NewWorldScope(map[string]store.TypeResolution{"doc": {Chain: faces, Fallback: store.FallbackExclude}})
	}
	total := 0
	for name, world := range map[string]store.WorldScope{
		"draft first": chain("draft", "published"), "published first": chain("published", "draft"),
		"published only": chain("published"),
	} {
		for i, user := range append(slices.Clone(users), users...) {
			client := i >= len(users)
			t.Run(fmt.Sprintf("%s/%s/client %v", name, user, client), func(t *testing.T) {
				ctx, r := rowRequest(t, d, user)
				if client {
					p := principal.VerifiedFrom(user, "test", principal.Claims{PrincipalType: "app"})
					ctx = principal.With(ctx, p)
					var oErr error
					r, oErr = OpenRequest(ctx, d, p)
					require.NoError(t, oErr)
				}
				shown := listedDocs(ctx, t, st, r.ReadQuery(ctx, "doc"), world)
				for _, status := range []string{"", "final"} {
					hop := TraversalHop{RelationTypes: []string{"about"}, EntityType: "doc"}
					var want []string
					for _, e := range shown {
						if status == "" || e.Properties["status"] == status {
							want = append(want, "T-"+e.ID)
						}
					}
					if status != "" {
						hop.Props = []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: status}}
					}
					pred, gErr := r.GateTraversal(ctx, "task", world, hop)
					if errors.Is(gErr, ErrTraversalDenied) {
						require.Empty(t, shown)
						continue
					}
					require.NoError(t, gErr)
					var got []string
					for e, qErr := range st.GraphQuery(ctx, TraversalQuery("task", hop, pred)) {
						require.NoError(t, qErr)
						got = append(got, e.ID)
					}
					require.Equal(t, want, got, "status %q", status)
					total += len(got)
				}
			})
		}
	}
	require.Greater(t, total, 20)
}

// listedDocs is the list of rq's type that a reader of world sees.
func listedDocs(
	ctx context.Context, t *testing.T, st store.Store, rq ReadQueryResult, world store.WorldScope,
) []*entity.Entity {
	t.Helper()
	var out []*entity.Entity
	if rq.DenyAll {
		return nil
	}
	rows := st.ListEntities(ctx, store.EntityQuery{Type: "doc", Faces: store.InWorld(world), FaceIn: rq.Faces})
	if !rq.AllowAll {
		q := *rq.Query
		q.Faces, q.FaceIn = store.InWorld(world), rq.Faces
		rows = st.GraphQuery(ctx, q)
	}
	for e, err := range rows {
		require.NoError(t, err)
		out = append(out, e)
	}
	return out
}
