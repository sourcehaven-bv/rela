package configpipe

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/configtree"
)

type mapSource map[string]string

func (m mapSource) Load(_ context.Context, name string) ([]byte, error) {
	data, ok := m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(data), nil
}

type editStep struct {
	name  string
	trust Trust
	edit  func(*Files)
}

func (s editStep) Name() string { return s.name }

func (s editStep) Trust() Trust { return s.trust }

func (s editStep) Apply(_ context.Context, files *Files) error {
	s.edit(files)
	return nil
}

func hostStep(t *testing.T, src mapSource) *HostStep {
	t.Helper()
	h, err := NewHostStep(src)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestNewHostStep_RejectsNilSource(t *testing.T) {
	if _, err := NewHostStep(nil); err == nil {
		t.Fatal("want an error for a nil source")
	}
}

func TestRun_HostStepReadsFilesAndIncludes(t *testing.T) {
	src := mapSource{
		"schema.yaml":   "includes: [isms.yaml]\nentities:\n  ticket:\n    label: Ticket\n",
		"isms.yaml":     "namespace: isms\nentities:\n  risk:\n    label: Risk\n",
		"app.yaml":      "app:\n  title: Demo\n",
		"scripts/x.lua": "return 1",
	}
	res, err := Run(context.Background(), []Step{hostStep(t, src)})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(res.Files.Names(), ","), "app.yaml,isms.yaml,schema.yaml"; got != want {
		t.Fatalf("files %s, want %s", got, want)
	}
	for _, name := range res.Files.Names() {
		data, _ := res.Files.Get(name)
		if string(data) != src[name] {
			t.Errorf("%s: bytes changed", name)
		}
	}
	host, ok := res.Step(HostStepName)
	if !ok || host.Trust != Trusted {
		t.Fatalf("host step result %+v", host)
	}
	if !hasChange(host.Changes, "isms.yaml", "entities.risk.label", configtree.Added) {
		t.Errorf("include not diffed: %+v", host.Changes)
	}
}

func TestRun_MissingIncludeIsAnError(t *testing.T) {
	src := mapSource{"schema.yaml": "includes: [gone.yaml]\n"}
	_, err := Run(context.Background(), []Step{hostStep(t, src)})
	if err == nil || !strings.Contains(err.Error(), "gone.yaml") {
		t.Fatalf("err %v, want one naming gone.yaml", err)
	}
}

func TestRun_StepChangesAreClassifiedAndBlamed(t *testing.T) {
	src := mapSource{"schema.yaml": "entities:\n  ticket:\n    label: Ticket\n"}
	pkg := editStep{name: "pkg.main", trust: Gated, edit: func(f *Files) {
		f.Set("schema.yaml", []byte("entities:\n  ticket:\n    label: Issue\n"+
			"transforms:\n  pdf:\n    command: [pandoc]\n"))
	}}
	res, err := Run(context.Background(), []Step{hostStep(t, src), pkg})
	if err != nil {
		t.Fatal(err)
	}
	step, _ := res.Step("pkg.main")
	if len(step.Changes) != 2 {
		t.Fatalf("changes %+v", step.Changes)
	}
	classes := map[string]configtree.Class{}
	for _, c := range step.Changes {
		classes[c.Path] = c.Class
	}
	if classes["entities.ticket.label"] != configtree.Editable || classes["transforms.pdf.command"] != configtree.Locked {
		t.Fatalf("classes %v", classes)
	}
	writes := res.Blame("schema.yaml:entities.ticket.label")
	if len(writes) != 2 || writes[0].Step != HostStepName || writes[1].Step != "pkg.main" {
		t.Fatalf("blame %+v", writes)
	}
	if got := res.Blame("transforms"); len(got) != 1 || got[0].Step != "pkg.main" {
		t.Fatalf("blame of a prefix %+v", got)
	}
	if got := res.Blame("nothing.here"); len(got) != 0 {
		t.Fatalf("blame of an unknown path %+v", got)
	}
}

func TestRun_UndiffableFileIsAProblemNotAFailure(t *testing.T) {
	src := mapSource{"app.yaml": "base: &b {title: x}\napp: *b\n"}
	res, err := Run(context.Background(), []Step{hostStep(t, src)})
	if err != nil {
		t.Fatal(err)
	}
	host, _ := res.Step(HostStepName)
	if len(host.Problems) != 1 || !strings.Contains(host.Problems[0], "app.yaml") {
		t.Fatalf("problems %v", host.Problems)
	}
	if data, _ := res.Files.Get("app.yaml"); string(data) != src["app.yaml"] {
		t.Fatal("bytes of an undiffable file changed")
	}
}

func TestRun_RejectsBadStepLists(t *testing.T) {
	src := mapSource{}
	cases := map[string][]Step{
		"no steps":  nil,
		"nil step":  {nil},
		"duplicate": {hostStep(t, src), hostStep(t, src)},
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Run(context.Background(), steps); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

type failingSource struct{}

func (failingSource) Load(context.Context, string) ([]byte, error) {
	return nil, errors.New("disk on fire")
}

func TestRun_ReadErrorFailsTheStep(t *testing.T) {
	h, err := NewHostStep(failingSource{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Run(context.Background(), []Step{h})
	if err == nil || !strings.Contains(err.Error(), "step host") {
		t.Fatalf("err %v", err)
	}
}

func hasChange(cs []configtree.Change, file, path string, kind configtree.Kind) bool {
	for _, c := range cs {
		if string(c.File) == file && c.Path == path && c.Kind == kind {
			return true
		}
	}
	return false
}

func TestRemovedSchemaIncludeRetainsProtection(t *testing.T) {
	before := NewFiles()
	before.SetSchemaInclude("rules.yaml", []byte("validations:\n  - {name: v, entity_type: ticket, enforce: write}\n"))
	changes, problems := NewFiles().ChangesSince(before)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	for _, change := range changes {
		if change.File == "rules.yaml" && change.Kind == configtree.Removed && change.Class == configtree.Protective {
			return
		}
	}
	t.Fatalf("no protective change for deleted validation: %+v", changes)
}
