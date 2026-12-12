package metamodel

import (
	"strings"
	"testing"
)

const transformsBaseEntities = `
version: "1.0"
entities:
  task:
    label: Task
    id_prefix: "TASK-"
    id_type: sequential
    properties:
      title:
        type: string
`

func TestParse_Transforms(t *testing.T) {
	tests := []struct {
		name       string
		transforms string
		wantErr    bool
		wantErrHas string
	}{
		{
			name: "valid pdf transform",
			transforms: `
transforms:
  pdf:
    from: markdown
    command: ["pandoc", "-o", "{out}", "{in}"]
    produces: application/pdf
`,
			wantErr: false,
		},
		{
			name: "from defaults to markdown when omitted",
			transforms: `
transforms:
  pdf:
    command: ["pandoc"]
    produces: application/pdf
`,
			wantErr: false,
		},
		{
			name: "empty command rejected",
			transforms: `
transforms:
  pdf:
    from: markdown
    command: []
    produces: application/pdf
`,
			wantErr:    true,
			wantErrHas: "command is required",
		},
		{
			name: "missing produces rejected",
			transforms: `
transforms:
  pdf:
    command: ["pandoc"]
`,
			wantErr:    true,
			wantErrHas: "produces (content-type) is required",
		},
		{
			name: "malformed produces rejected",
			transforms: `
transforms:
  pdf:
    command: ["pandoc"]
    produces: "not a media type at all"
`,
			wantErr:    true,
			wantErrHas: "invalid produces",
		},
		{
			name:       "CRLF in produces rejected",
			transforms: "\ntransforms:\n  pdf:\n    command: [\"pandoc\"]\n    produces: \"application/pdf\\r\\nX-Evil: 1\"\n",
			wantErr:    true,
			wantErrHas: "invalid produces",
		},
		{
			name: "unsupported from rejected",
			transforms: `
transforms:
  weird:
    from: html
    command: ["x"]
    produces: text/html
`,
			wantErr:    true,
			wantErrHas: "unsupported from",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(transformsBaseEntities + tc.transforms))
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.wantErrHas != "" && !strings.Contains(err.Error(), tc.wantErrHas) {
					t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErrHas)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestParse_Transforms_Parsed(t *testing.T) {
	m, err := Parse([]byte(transformsBaseEntities + `
transforms:
  pdf:
    from: markdown
    command: ["pandoc", "-o", "{out}", "{in}"]
    produces: application/pdf
`))
	if err != nil {
		t.Fatal(err)
	}
	def, ok := m.Transforms["pdf"]
	if !ok {
		t.Fatal("pdf transform not parsed")
	}
	if def.Produces != "application/pdf" {
		t.Errorf("produces = %q", def.Produces)
	}
	if len(def.Command) != 4 || def.Command[0] != "pandoc" {
		t.Errorf("command = %v", def.Command)
	}
}

// TestParse_Transforms_CanonicalizesFrom pins that an omitted `from` is written
// back as "markdown" at load, so downstream consumers (the transform registry
// projection, the engine) read the resolved value and never re-default it.
func TestParse_Transforms_CanonicalizesFrom(t *testing.T) {
	m, err := Parse([]byte(transformsBaseEntities + `
transforms:
  pdf:
    command: ["pandoc"]
    produces: application/pdf
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Transforms["pdf"].From; got != transformFormatMarkdown {
		t.Errorf("From = %q, want canonicalized to %q", got, transformFormatMarkdown)
	}
}

func TestCheckTransformReadPath(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{in: "templates/pdf/", want: "templates/pdf"},
		{in: "templates/pdf/header.tex", want: "templates/pdf/header.tex"},
		{in: "templates", wantErr: true},
		{in: "templates/", wantErr: true},
		{in: "", wantErr: true},
		{in: ".", wantErr: true},
		{in: "/etc/passwd", wantErr: true},
		{in: "/templates/pdf", wantErr: true},
		{in: "../templates/pdf", wantErr: true},
		{in: "templates/../entities", wantErr: true},
		{in: "templates/./pdf", wantErr: true},
		{in: "templates//pdf", wantErr: true},
		{in: "templates/.git", wantErr: true},
		{in: "templates/pdf/.env", wantErr: true},
		{in: ".rela/secrets.yaml", wantErr: true},
		{in: "entities", wantErr: true},
		{in: "entities/task/TASK-1.md", wantErr: true},
		{in: "Templates/pdf", wantErr: true},
		{in: `templates\pdf`, wantErr: true},
		{in: "templates/pdf\x00", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := CheckTransformReadPath(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParse_TransformSandbox(t *testing.T) {
	tests := []struct {
		name, transforms, wantErrHas string
	}{
		{
			name: "read path and placeholder",
			transforms: `
transforms:
  pdf:
    sandbox: {read: [templates/pdf/]}
    command: [pandoc, "--lua-filter={project}/templates/pdf/f.lua", -o, "{out}", "{in}"]
    produces: application/pdf
`,
		},
		{
			name: "placeholder without read paths",
			transforms: `
transforms:
  pdf:
    command: [pandoc, -H, "{project}/templates/pdf/h.tex"]
    produces: application/pdf
`,
			wantErrHas: "sandbox.read lists no path",
		},
		{
			name: "placeholder in command[0]",
			transforms: `
transforms:
  pdf:
    sandbox: {read: [templates/bin]}
    command: ["{project}/templates/bin/convert"]
    produces: application/pdf
`,
			wantErrHas: "command[0] may not use",
		},
		{
			name: "invalid read path reported once",
			transforms: `
transforms:
  pdf:
    sandbox: {read: [../x]}
    command: [pandoc, "{project}/templates/x"]
    produces: application/pdf
`,
			wantErrHas: `sandbox.read "../x"`,
		},
		{
			name: "read path outside templates",
			transforms: `
transforms:
  pdf:
    sandbox: {read: [.rela/secrets.yaml]}
    command: [pandoc]
    produces: application/pdf
`,
			wantErrHas: `sandbox.read ".rela/secrets.yaml"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, err := Parse([]byte(transformsBaseEntities + tc.transforms))
			if tc.wantErrHas == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got := m.Transforms["pdf"].Sandbox.Read; len(got) != 1 || got[0] != "templates/pdf" {
					t.Errorf("read = %v, want canonical [templates/pdf]", got)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErrHas) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErrHas)
			}
			if strings.HasPrefix(tc.wantErrHas, `sandbox.read "`) && strings.Contains(err.Error(), "lists no path") {
				t.Errorf("an invalid entry also reported a missing list: %v", err)
			}
		})
	}
}
