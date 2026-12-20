package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/config"
	"github.com/Sourcehaven-BV/rela/internal/output"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func configPipelineServices(t *testing.T) *readServices {
	t.Helper()
	fs := storage.NewMemFS()
	if err := fs.MkdirAll("/p", 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"/p/schema.yaml": "entities:\n  ticket:\n    label: Ticket\ntransforms:\n  pdf:\n    command: [pandoc]\n",
		"/p/app.yaml":    "navigation:\n  - label: Tickets\n    list: tickets\n",
	}
	for name, data := range files {
		if err := fs.WriteFile(name, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &readServices{Config: config.NewFSLoader(fs, "/p")}
}

func TestConfigSteps_JSONSummarizesTheHostStep(t *testing.T) {
	buf := withOutput(t, output.FormatJSON)
	if err := (&ConfigStepsCmd{}).Run(context.Background(), configPipelineServices(t)); err != nil {
		t.Fatal(err)
	}
	var rows []stepSummary
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, buf)
	}
	if len(rows) != 1 || rows[0].Name != "host" || rows[0].Classes["locked"] != 1 || rows[0].Kinds["added"] != 4 {
		t.Fatalf("rows %+v", rows)
	}
}

func TestConfigDiff_FiltersAndRejectsUnknownSteps(t *testing.T) {
	svc := configPipelineServices(t)
	buf := withOutput(t, output.FormatTable)
	if err := (&ConfigDiffCmd{Step: "host", Class: "locked"}).Run(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(buf.String()); !strings.Contains(got, "schema.yaml:transforms.pdf.command") ||
		strings.Contains(got, "app.yaml") {

		t.Fatalf("output %q", got)
	}
	err := (&ConfigDiffCmd{Step: "nope"}).Run(context.Background(), svc)
	if err == nil || !strings.Contains(err.Error(), "steps: host") {
		t.Fatalf("err %v", err)
	}
}

func TestConfigBlame_NamesTheStepByIdentity(t *testing.T) {
	buf := withOutput(t, output.FormatTable)
	cmd := &ConfigBlameCmd{Path: "app.yaml:navigation.[label=Tickets].list"}
	if err := cmd.Run(context.Background(), configPipelineServices(t)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "host") {
		t.Fatalf("output %q", buf)
	}
	buf.Reset()
	if err := (&ConfigBlameCmd{Path: "nothing"}).Run(context.Background(), configPipelineServices(t)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "No step wrote nothing") {
		t.Fatalf("output %q", buf)
	}
}
