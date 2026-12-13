package metamodel

import (
	"strings"
	"testing"
)

// copyFixture is a metamodel with two faced types and one relation, so
// each validation case varies only the copy definition.
func copyFixture(copies map[string]CopyDef) *Metamodel {
	m := &Metamodel{
		Entities: map[string]EntityDef{
			"page": {
				Label: "Page",
				Faces: map[string]FaceDef{"draft": {}, "published": {}},
				Properties: map[string]PropertyDef{
					"title":  {Type: "string"},
					"status": {Type: "string"},
					"scan":   {Type: PropertyTypeFile},
					"remote": {Type: PropertyTypeExternalRef},
					"slug":   {Type: "string", Computed: "entity.title"},
				},
			},
			"ticket": {
				Label:      "Ticket",
				Properties: map[string]PropertyDef{"title": {Type: "string"}},
			},
		},
		Relations: map[string]RelationDef{
			// Content-scoped: copyable.
			"implements": {
				From: []string{"page"}, To: []string{"ticket"},
				Scope: ScopeContent,
			},
			// Identity-scoped: NOT copyable — it attaches to the bare id.
			"owned-by": {
				From: []string{"page"}, To: []string{"ticket"},
				Scope: ScopeIdentityExplicit,
			},
			// Content-scoped but originating elsewhere.
			"blocks": {
				From: []string{"ticket"}, To: []string{"page"},
				Scope: ScopeContent,
			},
		},
		Copies: copies,
	}
	m.InitAliases()
	return m
}

// TestValidateCopies_FieldsAllRejectedCrossEntity is the load error the
// cross-entity half of the elevation split turns on.
//
// A cross-entity copy reads through the CALLER'S visibility gate, so
// `fields: all` would copy whatever survived redaction as though it were the
// whole entity — destroying every field the principal could not see. That is
// the redacted read-modify-write forbidden everywhere else in this codebase,
// and it is refused at LOAD so an operator gets a startup message instead of
// silent field destruction on the first copy.
func TestValidateCopies_FieldsAllRejectedCrossEntity(t *testing.T) {
	t.Parallel()

	// Cross-entity: refused.
	errs := validateCopies(copyFixture(map[string]CopyDef{
		"spawn": {From: "ticket", To: "new ticket", AllFields: true},
	}))
	if len(errs) == 0 {
		t.Fatal("`fields: all` on a cross-entity copy must be a load error — it " +
			"would write a redacted entity")
	}
	joined := strings.Join(errs, "\n")
	if !strings.Contains(joined, "visibility gate") {
		t.Errorf("the error must explain WHY, so the operator does not read it as "+
			"an arbitrary restriction; got: %s", joined)
	}

	// Same-entity: allowed — it runs elevated, so every field is readable and
	// a full replace is the promote case.
	if errs := validateCopies(copyFixture(map[string]CopyDef{
		"promote": {From: "page@draft", To: "page@published", AllFields: true, Guard: guarded},
	})); len(errs) != 0 {
		t.Errorf("`fields: all` is the promote case and must be allowed on a "+
			"same-entity copy; got: %v", errs)
	}
}

// guarded is the guard every definition targeting a non-default face must
// carry — see validateCopy's guarded-face check.
var guarded = CopyGuard{Permission: "promote-page"}

func TestValidateCopies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		def     CopyDef
		wantErr string // substring; empty = must validate
	}{
		{
			name: "valid same-entity promote",
			def:  CopyDef{From: "page@draft", To: "page@published", AllFields: true, Guard: guarded},
		},
		{
			name: "valid cross-entity spawn",
			def: CopyDef{
				From: "ticket", To: "new ticket",
				Fields: map[string]string{"title": "Follow-up: {{source.title}}"},
			},
		},
		{
			name:    "undeclared source type",
			def:     CopyDef{From: "nosuchtype@draft", To: "page@published", AllFields: true},
			wantErr: "entity type \"nosuchtype\" is not declared",
		},
		{
			name:    "undeclared face on a declared type",
			def:     CopyDef{From: "page@nosuchstate", To: "page@published", AllFields: true},
			wantErr: "declares no content state \"nosuchstate\"",
		},
		{
			name:    "a type with no faces cannot name a face",
			def:     CopyDef{From: "ticket@draft", To: "page@published", AllFields: true},
			wantErr: "declares no content state \"draft\"",
		},
		{
			name: "undeclared target field",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				Fields: map[string]string{"nosuchfield": "x"},
			},
			wantErr: "declares no property \"nosuchfield\"",
		},
		{
			name: "set beside fields: all",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Set: map[string]string{"status": "{{today}}"},
			},
		},
		{
			name: "set needs fields: all",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				Fields: map[string]string{"title": "{{new.title}}"}, Set: map[string]string{"status": "x"},
			},
			wantErr: "`set` needs `fields: all`",
		},
		{
			name: "set names an undeclared property",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Set: map[string]string{"nosuchfield": "x"},
			},
			wantErr: "set: entity type \"page\" declares no property \"nosuchfield\"",
		},
		{
			name: "set and keep name the same property",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Keep: []string{"status"}, Set: map[string]string{"status": "x"},
			},
			wantErr: "set: \"status\" is also under `keep:`",
		},
		{
			name: "set names a file property",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Set: map[string]string{"scan": "x"},
			},
			wantErr: "set: \"scan\" is a file property",
		},
		{
			name: "set names an external ref",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Set: map[string]string{"remote": "x"},
			},
			wantErr: "set: \"remote\" is an external ref",
		},
		{
			name: "set names a computed property",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Set: map[string]string{"slug": "x"},
			},
			wantErr: "set: \"slug\" is computed by rela",
		},
		{
			name: "keep beside fields: all",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Keep: []string{"status"},
			},
		},
		{
			name: "keep needs fields: all",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				Fields: map[string]string{"title": "{{source.title}}"}, Keep: []string{"status"},
			},
			wantErr: "`keep` needs `fields: all`",
		},
		{
			name: "keep names an undeclared property",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Keep: []string{"nosuchfield"},
			},
			wantErr: "keep: entity type \"page\" declares no property \"nosuchfield\"",
		},
		{
			name: "keep lists a name twice",
			def: CopyDef{
				From: "page@draft", To: "page@published", Guard: guarded,
				AllFields: true, Keep: []string{"status", "status"},
			},
			wantErr: "keep: \"status\" is listed twice",
		},
		{
			name: "invalid relation mode",
			def: CopyDef{
				From: "page@draft", To: "page@published", AllFields: true, Guard: guarded,
				Relations: map[string]string{"implements": "copy"},
			},
			wantErr: "is not a valid mode",
		},
		{
			name: "undeclared relation type",
			def: CopyDef{
				From: "page@draft", To: "page@published", AllFields: true, Guard: guarded,
				Relations: map[string]string{"nosuchrel": "merge"},
			},
			wantErr: "relation type \"nosuchrel\" is not declared",
		},
		{
			name: "relation cannot originate from the target type",
			def: CopyDef{
				From: "page@draft", To: "page@published", AllFields: true, Guard: guarded,
				// blocks runs FROM ticket, so a page face cannot hold one.
				Relations: map[string]string{"blocks": "merge"},
			},
			wantErr: "cannot originate from entity type \"page\"",
		},
		{
			name:    "copies nothing",
			def:     CopyDef{From: "page@draft", To: "page@published", Guard: guarded},
			wantErr: "copies no fields",
		},
		{
			name: "both fields: all and a mapping",
			def: CopyDef{
				From: "page@draft", To: "page@published", AllFields: true, Guard: guarded,
				Fields: map[string]string{"title": "x"},
			},
			wantErr: "declares both",
		},
		{
			name:    "a new target must not name a face",
			def:     CopyDef{From: "ticket", To: "new ticket@draft", AllFields: true},
			wantErr: "must not name one",
		},
		{
			name:    "empty from",
			def:     CopyDef{From: "", To: "page@published", AllFields: true, Guard: guarded},
			wantErr: "empty target",
		},
		{
			name:    "a guarded face requires a guard",
			def:     CopyDef{From: "page@draft", To: "page@published", AllFields: true},
			wantErr: "declares no `guard:",
		},
		{
			name: "an identity-scoped relation cannot be copied",
			def: CopyDef{
				From: "page@draft", To: "page@published", AllFields: true, Guard: guarded,
				Relations: map[string]string{"owned-by": "merge"},
			},
			wantErr: "is identity-scoped",
		},
		{
			name: "guard.when is refused while unimplemented",
			def: CopyDef{
				From: "page@draft", To: "page@published", AllFields: true,
				Guard: CopyGuard{Permission: "promote", When: "source.status == 'approved'"},
			},
			wantErr: "not implemented yet",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			errs := validateCopies(copyFixture(map[string]CopyDef{"c": tc.def}))
			joined := strings.Join(errs, "\n")
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("must validate; got: %s", joined)
				}
				return
			}
			if !strings.Contains(joined, tc.wantErr) {
				t.Errorf("want an error containing %q; got: %s", tc.wantErr, joined)
			}
		})
	}
}

// TestCopyDef_IsSameEntity pins the ELEVATION BOUNDARY. Getting this
// predicate wrong in the permissive direction means a cross-entity copy runs
// elevated, which launders fields the principal cannot read into an entity
// with a different audience.
func TestCopyDef_IsSameEntity(t *testing.T) {
	t.Parallel()
	tests := []struct {
		from, to string
		want     bool
	}{
		{"page@draft", "page@published", true},
		{"page", "page@draft", true},
		{"ticket", "new ticket", false},
		{"page@draft", "new page", false},
		{"page@draft", "ticket@draft", false},
		{"", "page@published", false}, // unparseable: not same-entity
		{"page@draft", "", false},     // unparseable: not same-entity
		{"page@draft", "new ticket@draft", false},
	}
	for _, tc := range tests {
		def := CopyDef{From: tc.from, To: tc.to}
		if got := def.IsSameEntity(); got != tc.want {
			t.Errorf("IsSameEntity(%q -> %q) = %v, want %v — this predicate decides "+
				"whether the copy runs ELEVATED", tc.from, tc.to, got, tc.want)
		}
	}
}

// TestValidateCopies_Landing pins `on_success.landing` (TKT-5SZG2L): the two
// scalars, a declared world, a face the TARGET type declares — and the
// refusals for anything else, at load rather than as a dead navigation.
func TestValidateCopies_Landing(t *testing.T) {
	t.Parallel()
	base := func(landing CopyLanding) map[string]CopyDef {
		return map[string]CopyDef{"publish": {
			From: "page@draft", To: "page@published", AllFields: true,
			Guard:     CopyGuard{Permission: "publish"},
			OnSuccess: CopyOnSuccess{Landing: landing},
		}}
	}
	for _, tc := range []struct {
		name    string
		landing CopyLanding
		wantErr string
	}{
		{"undeclared means written", CopyLanding{}, ""},
		{"written", CopyLanding{Mode: LandingWritten}, ""},
		{"stay", CopyLanding{Mode: LandingStay}, ""},
		{"a declared world", CopyLanding{World: "site"}, ""},
		{"default beside declared worlds", CopyLanding{World: "default"}, `world "default" does not exist when worlds are declared`},
		{"a face the target type declares", CopyLanding{Face: "draft"}, ""},
		{"an unknown scalar", CopyLanding{Mode: "elsewhere"}, `must be "written", "stay"`},
		{"an undeclared world", CopyLanding{World: "nope"}, `world "nope" is not declared`},
		{"a face the target type lacks", CopyLanding{Face: "nl"}, `names face "nl"`},
		{"both a world and a face", CopyLanding{World: "site", Face: "draft"}, "pick one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := copyFixture(base(tc.landing))
			m.Worlds = map[string]WorldDef{"site": {Select: []string{"published"}, Otherwise: OtherwiseDefault}}
			errs := validateCopies(m)
			joined := strings.Join(errs, "\n")
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("unexpected errors: %s", joined)
				}
				return
			}
			if !strings.Contains(joined, tc.wantErr) {
				t.Fatalf("want an error containing %q, got %q", tc.wantErr, joined)
			}
		})
	}
}

func TestValidateCopies_GuardValidations(t *testing.T) {
	t.Parallel()
	rules := []ValidationRule{
		{Name: "page-ready", EntityType: "page", Then: []string{"status=ready"}},
		{Name: "draft-ready", EntityType: "page", Faces: []string{"draft"}, Then: []string{"status=ready"}},
		{Name: "published-only", EntityType: "page", Faces: []string{"published"}, Then: []string{"status=ready"}},
		{Name: "ticket-rule", EntityType: "ticket", Then: []string{"title!="}},
		{Name: "any-type", Then: []string{"title!="}},
	}
	for _, tc := range []struct {
		name    string
		rules   []string
		wantErr string
	}{
		{"none", nil, ""},
		{"a rule on the source type", []string{"page-ready"}, ""},
		{"a rule scoped to the source face", []string{"draft-ready"}, ""},
		{"a rule on every type", []string{"any-type"}, ""},
		{"several rules", []string{"page-ready", "draft-ready"}, ""},
		{"an undeclared rule", []string{"nope"}, `names "nope", which is not a declared validation rule`},
		{"a rule on another type", []string{"ticket-rule"}, `names "ticket-rule", which does not apply to type "page"`},
		{"a rule on another face", []string{"published-only"}, `does not check the face "draft"`},
		{"a rule named twice", []string{"page-ready", "page-ready"}, `names "page-ready" twice`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := copyFixture(map[string]CopyDef{"publish": {
				From: "page@draft", To: "page@published", AllFields: true,
				Guard: CopyGuard{Permission: "publish", Validations: tc.rules},
			}})
			m.Validations = rules
			joined := strings.Join(validateCopies(m), "\n")
			if tc.wantErr == "" {
				if joined != "" {
					t.Fatalf("unexpected errors: %s", joined)
				}
				return
			}
			if !strings.Contains(joined, tc.wantErr) {
				t.Fatalf("want an error containing %q, got %q", tc.wantErr, joined)
			}
		})
	}
}
