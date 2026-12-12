package validator_test

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/validator"
)

func TestCopyGuardProblems(t *testing.T) {
	t.Parallel()
	const meta = `version: "1"
entities:
  report:
    label: Report
    id_prefix: REP
    faces: { draft: {}, published: {} }
    properties: { status: { type: string } }
  risk:
    label: Risk
    id_prefix: RISK
    properties: { title: { type: string } }
relations:
  covers: { from: [report], to: [risk] }
validations:
  - name: ready
    entity_type: report
    then: ["status=ready"]
  - name: covered
    entity_type: report
    then_condition: "related(entity, 'covers')"
copies:
  publish:
    from: report@draft
    to: report@published
    fields: all
    guard: { permission: publish, validations: [ready, %s] }
`
	ok, err := metamodel.Parse([]byte(strings.Replace(meta, ", %s", "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if problems := validator.CopyGuardProblems(ok); len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	bad, err := metamodel.Parse([]byte(strings.Replace(meta, "%s", "covered", 1)))
	if err != nil {
		t.Fatal(err)
	}
	problems := validator.CopyGuardProblems(bad)
	if len(problems) != 1 || !strings.Contains(problems[0], `copy "publish"`) ||
		!strings.Contains(problems[0], "named face") {

		t.Fatalf("problems = %v, want one named-face problem for copy \"publish\"", problems)
	}
}
