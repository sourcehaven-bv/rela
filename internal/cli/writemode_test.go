package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/aclaudit"
	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/output"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

func scheduleServices(t *testing.T, schedules string) *readServices {
	t.Helper()
	svc := aclTestServices(t, hookMeta(), `
roles: {editor: {read: [incident], update: [incident]}}
assignments: {alice: editor}
client_baselines: {agents: {applies_to: [agent], writes: propose}}
`)
	fs := storage.NewMemFS()
	if err := fs.MkdirAll("/project", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fs.WriteFile("/project/schedules.yaml", []byte(schedules), 0o600); err != nil {
		t.Fatal(err)
	}
	overlayACLConfig(t, svc, config.NewFSLoader(fs, "/project"))
	return svc
}

func TestACLAudit_ProposingTasks(t *testing.T) {
	svc := scheduleServices(t, `
tasks:
  - {name: loud, script: a.lua, every: day, writes: propose, capabilities: {http: true}}
  - {name: quiet, script: a.lua, every: day, writes: propose}
  - {name: live, script: a.lua, every: day, capabilities: {http: true}}
`)
	tasks, err := proposingTasks(svc.Config)
	if err != nil || !slices.Equal(tasks, []aclaudit.ProposingTask{{Name: "loud", External: true}, {Name: "quiet"}}) {
		t.Fatalf("tasks = %v, %v, want loud and quiet", tasks, err)
	}
	buf := withOutput(t, output.FormatTable)
	if err := (&ACLAuditCmd{NoClassification: true}).Run(svc); err != nil {
		t.Fatalf("audit: %v\n%s", err, buf)
	}
	for _, want := range []string{"A17-baseline-proposes", "A18-proposing-task"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("output missing %s:\n%s", want, buf)
		}
	}

	broken := scheduleServices(t, "tasks: 3\n")
	if err := (&ACLAuditCmd{NoClassification: true, FailOn: "any"}).Run(broken); err == nil {
		t.Error("an unreadable schedules.yaml must fail a gated audit")
	}
	if err := (&ACLAuditCmd{NoClassification: true}).Run(broken); err != nil {
		t.Errorf("advisory audit = %v, want a warning only", err)
	}
}

func TestACLMap_ShowsProposalMode(t *testing.T) {
	svc := scheduleServices(t, "")
	for _, tc := range []struct {
		as   string
		want bool
	}{{"agent", true}, {"user", false}} {
		buf := withOutput(t, output.FormatTable)
		if err := (&ACLMapCmd{Principal: "alice", As: tc.as}).Run(context.Background(), svc); err != nil {
			t.Fatalf("map: %v", err)
		}
		if got := strings.Contains(buf.String(), "Writes: propose"); got != tc.want {
			t.Errorf("--as %s: mode shown = %v, want %v\n%s", tc.as, got, tc.want, buf)
		}
	}
}

func TestMcpCmd_WriteMode(t *testing.T) {
	if got := (&McpCmd{}).writeMode(); got != writemode.Live {
		t.Errorf("default = %v, want live", got)
	}
	if got := (&McpCmd{Propose: true}).writeMode(); got != writemode.Propose {
		t.Errorf("--propose = %v, want propose", got)
	}
}
