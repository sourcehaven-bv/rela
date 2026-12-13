package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/storage"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/testutil/logtest"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// copyChecksMeta declares a report whose publish copy requires that every
// risk it covers is treated (TKT-45B6U09). The Lua rule names each untreated
// risk, the way a deployment names the risks a report is missing. `secret`
// is a second risk-like type alice cannot read.
const copyChecksMeta = `
entities:
  report:
    label: Report
    id_prefix: REP
    faces:
      draft: {}
      published: {}
    properties:
      title: { type: string }
      classification: { type: string }
      pattern: { type: string }
  risk:
    label: Risk
    id_prefix: RISK
    properties:
      title: { type: string }
      treated: { type: boolean }
  secret:
    label: Secret
    id_prefix: SEC
    properties:
      title: { type: string }
      treated: { type: boolean }
relations:
  covers:
    from: [report]
    to: [risk, secret]
validations:
  - name: risks-treated
    entity_type: report
    faces: [draft]
    description: Every covered risk is treated.
    lua: |
      local out = {}
      for _, r in ipairs(rela.get_relations({from = entity.id, type = "covers"})) do
        if r.from_face == entity.face then
          local risk = rela.get_entity(r.to)
          if risk == nil or risk:prop("treated") ~= true then
            table.insert(out, { message = r.to .. " has no treatment" })
          end
        end
      end
      if #out == 0 then return nil end
      return out
copies:
  publish:
    from: report@draft
    to: report@published
    fields: all
    guard:
      permission: publish
      validations: [risks-treated]
`

// copyChecksApp builds an App over copyChecksMeta with REP-1's draft covering
// RISK-1 (untreated), RISK-2 (treated) and SEC-1 (untreated, unreadable to
// alice). treatAll marks RISK-1 treated as well. visible, when set, is
// alice's `visible:` grant.
func copyChecksApp(
	t *testing.T, treatAll bool, visible map[string][]acl.FieldGrant,
) (*App, *acl.Declarative, store.Store) {
	t.Helper()
	return copyChecksAppWithMeta(t, copyChecksMeta, treatAll, visible)
}

// copyChecksAppWithMeta is [copyChecksApp] over a variant of copyChecksMeta.
// alice also reads the types in extraRead.
func copyChecksAppWithMeta(
	t *testing.T, schema string, treatAll bool, visible map[string][]acl.FieldGrant, extraRead ...string,
) (*App, *acl.Declarative, store.Store) {
	t.Helper()
	meta, perr := metamodel.Parse([]byte(schema))
	if perr != nil {
		t.Fatalf("parse metamodel: %v", perr)
	}
	fs := storage.NewMemFS()
	paths := &project.Context{Root: "/project", CacheDir: "/project/.rela"}
	if err := fs.MkdirAll(paths.CacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths)).Store()
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		{ID: "REP-1", Type: "report", Face: "draft",
			Properties: map[string]any{"title": "Q4", "classification": "confidential", "pattern": "("}},
		{ID: "RISK-1", Type: "risk", Properties: map[string]any{"title": "r1", "treated": treatAll}},
		{ID: "RISK-2", Type: "risk", Properties: map[string]any{"title": "r2", "treated": true}},
		{ID: "SEC-1", Type: "secret", Properties: map[string]any{"title": "s", "treated": false}},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, to := range []string{"RISK-1", "RISK-2", "SEC-1"} {
		k := entity.RelationKey{From: "REP-1", FromFace: "draft", Type: "covers", To: to}
		if _, err := st.CreateRelation(ctx, k, &store.RelationData{}); err != nil {
			t.Fatal(err)
		}
	}
	d := mustNewACL(t, &acl.Policy{
		Roles: map[string]acl.RoleDef{"r": {
			Read: append([]string{"report", "risk"}, extraRead...), Create: []string{"risk"}, Update: []string{"report@draft"},
			Permissions: []string{"publish"}, Visible: visible,
		}},
		Assignments: map[string]string{"alice": "r"},
	}, st)
	svc := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths), appbuildtest.WithStore(st),
		appbuildtest.WithDeclarative(d))
	app := newAppFromParts(&Config{}, nil, newFixture())
	rebindApp(app, fs, paths, svc)
	setTestACL(t, app, d)
	app.schema.Publish(&Schema{Cfg: &Config{}, Meta: meta})
	app.setWorlds(fixedWorlds{scope: policyPublishedScope()})
	if err := SetWorldNeighbors(app, st, appbuild.RelationScopes(svc)); err != nil {
		t.Fatal(err)
	}
	resolver, err := affordances.New(meta, storeRelationLookup{st: st}, d)
	if err != nil {
		t.Fatal(err)
	}
	setTestResolver(t, app, &policyResolver{inner: resolver})
	return app, d, st
}

func TestCopyChecks_RefusalNamesTheReadableFailures(t *testing.T) {
	app, d, st := copyChecksApp(t, false, nil)
	rec := copyAs(t, app, d, "publish", `{"source_id":"REP-1"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var problem v1.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(problem.Type, "/copy_guard_failed") {
		t.Fatalf("type = %q", problem.Type)
	}
	if len(problem.Errors) != 1 {
		t.Fatalf("errors = %+v, want one finding", problem.Errors)
	}
	got := problem.Errors[0]
	if got.Code != "rule" || got.Detail != "risks-treated" || got.Message != "RISK-1 has no treatment" {
		t.Fatalf("finding = %+v", got)
	}
	if strings.Contains(rec.Body.String(), "SEC-1") {
		t.Fatalf("the refusal names an entity alice cannot read: %s", rec.Body)
	}
	if _, err := st.GetEntity(t.Context(), entity.Ref{ID: "REP-1", Face: "published"}); err == nil {
		t.Fatal("a refused copy wrote the published face")
	}
}

func TestCopyChecks_CopyRunsWhenTheRuleHolds(t *testing.T) {
	app, d, st := copyChecksApp(t, true, nil)
	rec := copyAs(t, app, d, "publish", `{"source_id":"REP-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if _, err := st.GetEntity(t.Context(), entity.Ref{ID: "REP-1", Face: "published"}); err != nil {
		t.Fatalf("published face: %v", err)
	}
}

func TestCopyChecks_HiddenSourcePropertyRefusesUnchecked(t *testing.T) {
	app, d, st := copyChecksApp(t, true, map[string][]acl.FieldGrant{"report": {{Field: "title"}}})
	rec := copyAs(t, app, d, "publish", `{"source_id":"REP-1"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var problem v1.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if len(problem.Errors) != 1 || problem.Errors[0].Code != "rule_unchecked" ||
		problem.Errors[0].Detail != "risks-treated" {

		t.Fatalf("errors = %+v, want one rule_unchecked finding", problem.Errors)
	}
	if strings.Contains(rec.Body.String(), "confidential") {
		t.Fatalf("the refusal quotes a hidden value: %s", rec.Body)
	}
	if _, err := st.GetEntity(t.Context(), entity.Ref{ID: "REP-1", Face: "published"}); err == nil {
		t.Fatal("a refused copy wrote the published face")
	}
}

// TestCopyChecks_FailingSelectorRefuses pins that a guard rule whose
// `when_condition:` cannot be evaluated on the source refuses the copy, so a
// value in the draft cannot switch the guard off (rela#409).
func TestCopyChecks_FailingSelectorRefuses(t *testing.T) {
	schema := strings.Replace(copyChecksMeta, "    description: Every covered risk is treated.\n",
		"    description: Every covered risk is treated.\n    when_condition: \"regex('abc', entity.pattern)\"\n", 1)
	app, d, st := copyChecksAppWithMeta(t, schema, false, nil)
	rec := copyAs(t, app, d, "publish", `{"source_id":"REP-1"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var problem v1.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if len(problem.Errors) != 1 || problem.Errors[0].Code != "rule_unchecked" {
		t.Fatalf("errors = %+v, want one rule_unchecked finding", problem.Errors)
	}
	if _, err := st.GetEntity(t.Context(), entity.Ref{ID: "REP-1", Face: "published"}); err == nil {
		t.Fatal("a refused copy wrote the published face")
	}
}

// TestCopyChecks_GraphRules pins that a guard may use `relations:` and
// `related(...)` on a faced source: a count covers only the edges of the face
// the copy reads, and an entity the caller cannot read is not judged.
func TestCopyChecks_GraphRules(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rule     string
		wantCode int
	}{
		{"enough edges on the draft", "relations: { covers: { min: 2, target_type: risk } }", http.StatusOK},
		{"an edge of the published face does not count", "relations: { covers: { min: 3, target_type: risk } }",
			http.StatusUnprocessableEntity},
		{"an untreated risk", "relations: { covers: { max: 0, target_type: risk, where: [treated=false] } }",
			http.StatusUnprocessableEntity},
		{"an untreated secret alice cannot read",
			"relations: { covers: { max: 0, target_type: secret, where: [treated=false] } }", http.StatusOK},
		{"a related entity", "then_condition: \"related(entity, 'owns')\"", http.StatusOK},
		{"no related entity", "then_condition: \"not related(entity, 'owns')\"", http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, d, st := copyChecksAppWithMeta(t, graphRuleSchema(tc.rule), false, nil)
			if err := st.CreateEntity(t.Context(), &entity.Entity{ID: "RISK-3", Type: "risk",
				Properties: map[string]any{"title": "r3", "treated": true}}); err != nil {
				t.Fatal(err)
			}
			for _, k := range []entity.RelationKey{
				{From: "REP-1", FromFace: "published", Type: "covers", To: "RISK-3"},
				{From: "REP-1", Type: "owns", To: "RISK-3"},
			} {
				if _, err := st.CreateRelation(t.Context(), k, &store.RelationData{}); err != nil {
					t.Fatal(err)
				}
			}
			rec := copyAs(t, app, d, "publish", `{"source_id":"REP-1"}`)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "rule_unchecked") {
				t.Fatalf("the rule did not run: %s", rec.Body)
			}
		})
	}
}

// graphRuleSchema is copyChecksMeta with the Lua rule replaced by rule, a
// content-scoped `covers` and an identity-scoped `owns`.
func graphRuleSchema(rule string) string {
	lua, copies := strings.Index(copyChecksMeta, "    lua: |"), strings.Index(copyChecksMeta, "copies:")
	schema := copyChecksMeta[:lua] + "    " + rule + "\n" + copyChecksMeta[copies:]
	return strings.Replace(schema, "    to: [risk, secret]\n",
		"    to: [risk, secret]\n    scope: content\n  owns:\n    from: [report]\n    to: [risk]\n", 1)
}

// TestCopyChecks_SourceOfAnotherType pins that a copy refuses a source that is
// not of its `from:` type. Its guard rules do not apply to such an entity, so
// the copy would otherwise go through unchecked.
func TestCopyChecks_SourceOfAnotherType(t *testing.T) {
	schema := strings.Replace(copyChecksMeta, "  risk:\n", `  memo:
    label: Memo
    id_prefix: MEMO
    faces:
      draft: {}
    properties:
      title: { type: string }
  risk:
`, 1) + `  escalate:
    from: report@draft
    to: new risk
    fields: { title: title }
    guard:
      permission: publish
      validations: [risks-treated]
`
	app, d, st := copyChecksAppWithMeta(t, schema, false, nil, "memo")
	if err := st.CreateEntity(t.Context(), &entity.Entity{ID: "MEMO-1", Type: "memo", Face: "draft",
		Properties: map[string]any{"title": "m"}}); err != nil {
		t.Fatal(err)
	}
	for source, wantType := range map[string]string{"REP-1": "copy_guard_failed", "MEMO-1": "not_found"} {
		rec := copyAs(t, app, d, "escalate", `{"source_id":"`+source+`","target_id":"RISK-77"}`)
		if rec.Code < http.StatusBadRequest || !strings.Contains(rec.Body.String(), wantType) {
			t.Errorf("%s: status = %d, want a %s refusal: %s", source, rec.Code, wantType, rec.Body)
		}
	}
	if _, err := st.GetEntity(t.Context(), entity.Ref{ID: "RISK-77"}); err == nil {
		t.Fatal("a refused copy wrote the target")
	}
}

type fakeRuleChecker struct{ res validator.RuleResult }

func (f fakeRuleChecker) CheckEntity(
	context.Context, metamodel.ValidationRule, *entity.Entity,
) validator.RuleResult {
	return f.res
}

func checkWith(t *testing.T, res validator.RuleResult) []entitymanager.CopyFinding {
	t.Helper()
	c := copyRuleChecker{rules: func() entityRuleChecker { return fakeRuleChecker{res: res} }}
	src := entitymanager.CopySource{Entity: &entity.Entity{ID: "REP-1", Type: "report", Face: "draft"}}
	out, err := c.CheckCopySource(t.Context(), []metamodel.ValidationRule{{Name: "ready"}}, src)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCopyRuleChecker_LogsFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    validator.RuleFailures
		want []string
	}{
		{"script", validator.RuleFailures{ScriptErrors: []*lua.ScriptError{{
			Path: "validations/ready.lua", LuaPath: "lib/risk.lua", LuaLine: 7, LuaMessage: "boom",
		}}}, []string{"rule=ready", "entity=REP-1", "path=lib/risk.lua", "line=7", "error=boom"}},
		{"load error", validator.RuleFailures{LoadErrors: []validator.LoadError{{RuleName: "ready", Message: "bad when"}}},
			[]string{"rule=ready", "entity=REP-1", "bad when", "unread_rows=0"}},
		{"long message", validator.RuleFailures{ScriptErrors: []*lua.ScriptError{{
			LuaMessage: strings.Repeat("x", maxCopyLogRunes) + "TAIL",
		}}}, []string{"xxx…"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logged := logtest.Capture(t, slog.LevelWarn)
			checkWith(t, validator.RuleResult{RuleFailures: tc.f})
			for _, want := range tc.want {
				if !strings.Contains(logged(), want) {
					t.Errorf("log misses %q: %s", want, logged())
				}
			}
			if strings.Contains(logged(), "TAIL") {
				t.Error("the message was not cut")
			}
		})
	}
}

func TestCopyRuleChecker_UnreadRowIsUnchecked(t *testing.T) {
	out := checkWith(t, validator.RuleResult{RuleFailures: validator.RuleFailures{
		Unread: []validator.UnreadRow{{}},
	}})
	if len(out) != 1 || !out[0].Unchecked || out[0].Rule != "ready" {
		t.Fatalf("findings = %+v, want one unchecked finding", out)
	}
}

func TestCopyRuleChecker_ScriptErrorIsUnchecked(t *testing.T) {
	out := checkWith(t, validator.RuleResult{RuleFailures: validator.RuleFailures{
		ScriptErrors: []*lua.ScriptError{{LuaMessage: "boom at /secret/path.lua:3"}},
	}})
	if len(out) != 1 || !out[0].Unchecked || out[0].Rule != "ready" {
		t.Fatalf("findings = %+v, want one unchecked finding", out)
	}
	if strings.Contains(out[0].Message, "/secret/path.lua") {
		t.Fatalf("the finding leaks script details: %q", out[0].Message)
	}
}

func TestCopyRuleChecker_BoundsTheRefusal(t *testing.T) {
	violations := make([]validator.RuleViolation, maxCopyFindings+25)
	for i := range violations {
		violations[i] = validator.RuleViolation{Message: strings.Repeat("x", maxCopyFindingRunes*4)}
	}
	out := checkWith(t, validator.RuleResult{Violations: violations})
	if len(out) != maxCopyFindings+1 {
		t.Fatalf("got %d findings, want %d", len(out), maxCopyFindings+1)
	}
	for _, f := range out[:maxCopyFindings] {
		if n := len([]rune(f.Message)); n > maxCopyFindingRunes+1 {
			t.Fatalf("message has %d runes, want at most %d", n, maxCopyFindingRunes+1)
		}
	}
	if want := "25 more problems are not shown."; out[maxCopyFindings].Message != want {
		t.Fatalf("summary = %q, want %q", out[maxCopyFindings].Message, want)
	}
}
