package dataentrywire

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
)

var flowToolNames = []string{"list_flow_tasks", "show_flow_run", "complete_flow_step"}

// flowServices builds the onboarding sample of flowcfg's testdata.
func flowServices(t *testing.T) *appbuild.Services {
	t.Helper()
	files := map[string]string{}
	for src, dst := range map[string]string{"schema.yaml": "metamodel.yaml", "acl.yaml": "acl.yaml",
		"flows.yaml": "flows.yaml", "app.yaml": "app.yaml"} {
		data, err := os.ReadFile(filepath.Join("..", "flowcfg", "testdata", src))
		if err != nil {
			t.Fatal(err)
		}
		files[dst] = string(data)
	}
	_, svc := projectServices(t, files)
	return svc
}

// TestRemoteMCPDeps_Flows pins that the remote server lists the flow tools
// for a project with flows, and none without.
func TestRemoteMCPDeps_Flows(t *testing.T) {
	names := remoteToolNames(t, flowServices(t))
	for _, name := range flowToolNames {
		if !slices.Contains(names, name) {
			t.Errorf("remote MCP does not list %s with flows.yaml", name)
		}
	}
	_, plain := channelsServices(t, "")
	names = remoteToolNames(t, plain)
	for _, name := range flowToolNames {
		if slices.Contains(names, name) {
			t.Errorf("remote MCP lists %s without flows.yaml", name)
		}
	}
}
