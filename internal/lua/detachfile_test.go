package lua_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

type fakeFileDetacher struct {
	got     []lua.DetachFileRequest
	tag     any
	err     error
	removed string
}

func (f *fakeFileDetacher) DetachFile(ctx context.Context, req lua.DetachFileRequest) (string, error) {
	f.got = append(f.got, req)
	f.tag = ctx.Value(ctxKey{})
	return f.removed, f.err
}

// runDetachFile runs src with f behind rela.detach_file (none when nil).
func runDetachFile(t *testing.T, f lua.FileDetacher, src string) (string, error) {
	t.Helper()
	deps, _ := newHistoryWorld(t)
	deps.DetachFile = f
	ctx := context.WithValue(connectorCtx(), ctxKey{}, "script")
	out, err := runOAuth(ctx, t, deps, lua.Capabilities{}, src)
	return strings.Trim(strings.TrimSpace(out), `"`), err
}

func TestDetachFile_Binding(t *testing.T) {
	f := &fakeFileDetacher{removed: "signed.pdf"}
	out, err := runDetachFile(t, f, `
local removed, err = rela.detach_file{entity = "DOC-1@draft", property = "signed", filename = "signed.pdf"}
rela.output(removed .. " " .. tostring(err))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "signed.pdf nil" {
		t.Errorf("output %q", out)
	}
	want := lua.DetachFileRequest{Entity: "DOC-1@draft", Property: "signed", Filename: "signed.pdf"}
	if len(f.got) != 1 || f.got[0] != want {
		t.Fatalf("requests %+v, want [%+v]", f.got, want)
	}
	if f.tag != "script" {
		t.Error("the detacher did not get the script's context")
	}
}

func TestDetachFile_FilenameIsOptionalAndNothingRemovedIsEmpty(t *testing.T) {
	f := &fakeFileDetacher{}
	out, err := runDetachFile(t, f, `
local removed, err = rela.detach_file{entity = "A", property = "p"}
rela.output("[" .. removed .. "] " .. tostring(err))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "[] nil" {
		t.Errorf("output %q", out)
	}
	if len(f.got) != 1 || f.got[0].Filename != "" {
		t.Errorf("requests %+v", f.got)
	}
}

func TestDetachFile_ErrorIsReturned(t *testing.T) {
	f := &fakeFileDetacher{err: errors.New("detach_file: permission denied")}
	out, err := runDetachFile(t, f, `
local removed, err = rela.detach_file{entity = "A", property = "p"}
rela.output(tostring(removed) .. " " .. err)`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "nil detach_file: permission denied" {
		t.Errorf("output %q", out)
	}
}

func TestDetachFile_AbsentWithoutDetacher(t *testing.T) {
	out, err := runDetachFile(t, nil, `rela.output(tostring(rela.detach_file))`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "nil" {
		t.Errorf("binding present without a detacher: %q", out)
	}
}

func TestDetachFile_RefusedInTx(t *testing.T) {
	deps, _ := newHistoryWorld(t)
	f := &fakeFileDetacher{}
	deps.DetachFile = f
	ctx := store.ContextInTx(connectorCtx())
	_, err := runOAuth(ctx, t, deps, lua.Capabilities{}, `rela.detach_file{entity = "A", property = "p"}`)
	if err == nil || !strings.Contains(err.Error(), "store transaction") {
		t.Fatalf("err = %v, want a transaction refusal", err)
	}
	if len(f.got) != 0 {
		t.Error("the detacher ran inside a transaction")
	}
}

func TestDetachFile_ArgumentMisuseRaises(t *testing.T) {
	for _, tc := range []struct{ name, args, want string }{
		{"no table", `"A"`, "table expected"},
		{"positional value", `{"A"}`, "string keys"},
		{"unknown option", `{entity = "A", property = "p", name = "x"}`, "unknown option name"},
		{"non-string filename", `{entity = "A", property = "p", filename = 3}`, "filename must be a string"},
		{"no entity", `{property = "p"}`, "entity is required"},
		{"no property", `{entity = "A"}`, "property is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFileDetacher{}
			_, err := runDetachFile(t, f, `rela.detach_file(`+tc.args+`)`)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if len(f.got) != 0 {
				t.Error("the detacher ran on a bad call")
			}
		})
	}
}
