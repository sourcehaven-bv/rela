package savehook_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/savehook"
)

const testSchema = `version: "1.0"
entities:
  shape:
    abstract: true
    label: Shape
    properties:
      name: {type: string}
  circle:
    extends: shape
    label: Circle
    id_prefix: "C-"
  person:
    label: Person
    plural: people
    id_prefix: "P-"
    properties:
      email: {type: string}
      age: {type: integer}
      active: {type: boolean}
      tags: {type: string, list: true}
      photo: {type: file}
      status: {type: enum, values: [open, closed]}
`

type files map[string]string

func (f files) Load(_ context.Context, name string) ([]byte, error) {
	if s, ok := f[name]; ok {
		return []byte(s), nil
	}
	return nil, fs.ErrNotExist
}

func testMeta(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	meta, err := metamodel.Parse([]byte(testSchema))
	if err != nil {
		t.Fatal(err)
	}
	return meta
}

func parse(t *testing.T, flows string, f files, policy *acl.Policy) (*savehook.Set, []string, error) {
	t.Helper()
	return savehook.Parse(context.Background(), []byte(flows), testMeta(t), policy, f)
}

func TestParse_LoadErrors(t *testing.T) {
	ok := files{"scripts/p.lua": `entity.email = string.lower(entity.email)`}
	cases := map[string]struct {
		flows string
		files files
		want  string
	}{
		"missing file": {"hooks:\n  person: {script: scripts/none.lua}\n", ok, "cannot read"},
		"outside scripts": {
			"hooks:\n  person: {script: lib/p.lua}\n", files{"lib/p.lua": "x = 1"}, "under scripts/",
		},
		"dot dot":          {"hooks:\n  person: {script: scripts/../p.lua}\n", ok, "under scripts/"},
		"not lua":          {"hooks:\n  person: {script: scripts/p.txt}\n", ok, "under scripts/"},
		"does not compile": {"hooks:\n  person: {script: scripts/bad.lua}\n", files{"scripts/bad.lua": "entity.x = "}, "does not compile"},
		"capabilities": {
			"hooks:\n  person: {script: scripts/p.lua, capabilities: [http]}\n", ok, "no capabilities",
		},
		"allow_acl_bypass": {
			"hooks:\n  person: {script: scripts/p.lua, allow_acl_bypass: true}\n", ok, "no ACL to bypass",
		},
		"unknown key": {"hooks:\n  person: {script: scripts/p.lua, when: x}\n", ok, "unknown key"},
		"no script":   {"hooks:\n  person: {description: x}\n", ok, "is required"},
		"non-literal pattern": {
			"hooks:\n  person: {script: scripts/re.lua}\n",
			files{"scripts/re.lua": `local p = "a" entity.email = re.replace(entity.email, p, "")`},
			"string literal",
		},
		"bad pattern": {
			"hooks:\n  person: {script: scripts/re.lua}\n",
			files{"scripts/re.lua": `entity.email = re.replace(entity.email, "(", "")`},
			"pattern",
		},
		"unknown type":  {"hooks:\n  robot: {script: scripts/p.lua}\n", ok, "unknown entity type"},
		"managed type":  {"hooks:\n  _flow-run: {script: scripts/p.lua}\n", ok, "managed by rela"},
		"abstract type": {"hooks:\n  shape: {script: scripts/p.lua}\n", ok, "abstract"},
		"two hooks for one type": {
			"hooks:\n  person: {script: scripts/p.lua}\n  person: {script: scripts/p.lua}\n", ok, "",
		},
		"not a mapping": {"hooks: [person]\n", ok, "mapping"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			set, _, err := parse(t, tc.flows, tc.files, nil)
			if err == nil {
				t.Fatalf("loaded: %v", set.Types())
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestParse_NoHooks(t *testing.T) {
	set, warnings, err := parse(t, "triggers: {}\n", files{}, nil)
	if err != nil || set != nil || len(warnings) > 0 {
		t.Fatalf("set=%v warnings=%v err=%v", set, warnings, err)
	}
	if set.Has("person") {
		t.Error("nil set has a hook")
	}
}

func TestParse_WarnsOnFieldRule(t *testing.T) {
	policy, err := acl.ParsePolicy([]byte(`roles:
  clerk:
    fields:
      person: [{field: email}]
`), "acl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f := files{"scripts/p.lua": `entity.email = "x" entity.status = "open"`}
	set, warnings, err := parse(t, "hooks:\n  person: {script: scripts/p.lua}\n", f, policy)
	if err != nil {
		t.Fatal(err)
	}
	if !set.Has("person") {
		t.Fatal("hook not loaded")
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], `"status"`) || !strings.Contains(warnings[0], "clerk") {
		t.Errorf("warnings = %v", warnings)
	}
}

func loadPersonHook(t *testing.T, src string) *savehook.Set {
	t.Helper()
	set, _, err := parse(t, "hooks:\n  person: {script: scripts/hooks/p.lua}\n", files{"scripts/hooks/p.lua": src}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestBeforeSave_DiffsStringForms(t *testing.T) {
	set := loadPersonHook(t, `
entity.email = string.lower(entity.email)
entity.age = entity.age
entity.active = "false"
entity.status = string.lower(entity.status)
entity.tags = nil
entity.nickname = "jo"
entity.photo_seen = tostring(entity.photo ~= nil)
`)
	props := map[string]any{
		"email": "Jo@X.NL", "age": 42, "active": true, "status": "OPEN",
		"tags": []any{"a"}, "photo": "abc.png",
	}
	res, err := set.BeforeSave(context.Background(), "person", props, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Name != "hooks/p.lua" {
		t.Errorf("name = %q", res.Name)
	}
	p := res.Patch.Properties
	if p["email"] != "jo@x.nl" || p["active"] != false || p["status"] != "open" || p["nickname"] != "jo" {
		t.Errorf("set = %#v", p)
	}
	if _, ok := p["age"]; ok {
		t.Error("an unchanged value was written")
	}
	if p["photo_seen"] != "false" {
		t.Error("a file property entered the hook")
	}
	if len(res.Patch.MetaUnset) != 1 || res.Patch.MetaUnset[0] != "tags" {
		t.Errorf("unset = %v", res.Patch.MetaUnset)
	}
	if got := strings.Join(res.Changed(), ","); got != "active,email,nickname,photo_seen,status,tags" {
		t.Errorf("changed = %s", got)
	}
}

func TestBeforeSave_TypesNewValues(t *testing.T) {
	set := loadPersonHook(t, `entity.age = "7" entity.tags = {"x", 2}`)
	res, err := set.BeforeSave(context.Background(), "person", map[string]any{}, map[string]any{"age": 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Patch.Properties["age"] != 7 {
		t.Errorf("age = %#v", res.Patch.Properties["age"])
	}
	tags, _ := res.Patch.Properties["tags"].([]any)
	if len(tags) != 2 || tags[1] != "2" {
		t.Errorf("tags = %#v", res.Patch.Properties["tags"])
	}
}

func TestBeforeSave_Errors(t *testing.T) {
	t.Run("refusal", func(t *testing.T) {
		set := loadPersonHook(t, `if old_entity == nil then error("no new people") end`)
		_, err := set.BeforeSave(context.Background(), "person", map[string]any{}, nil)
		var verr *metamodel.ValidationError
		if !errors.As(err, &verr) || verr.Type != metamodel.ValidationErrorHook || verr.Message != "no new people" {
			t.Errorf("err = %#v", err)
		}
	})
	t.Run("input over cap", func(t *testing.T) {
		set := loadPersonHook(t, `entity.email = "x"`)
		big := strings.Repeat("a", 70<<10)
		_, err := set.BeforeSave(context.Background(), "person", map[string]any{"email": big}, nil)
		var verr *metamodel.ValidationError
		if !errors.As(err, &verr) || verr.Type != metamodel.ValidationErrorHook {
			t.Errorf("err = %#v", err)
		}
	})
	t.Run("runtime error", func(t *testing.T) {
		set := loadPersonHook(t, `local x = nil; entity.email = x.y`)
		_, err := set.BeforeSave(context.Background(), "person", map[string]any{}, nil)
		var verr *metamodel.ValidationError
		if err == nil || errors.As(err, &verr) {
			t.Errorf("err = %v, want a runtime error", err)
		}
	})
	t.Run("writes a file property", func(t *testing.T) {
		set := loadPersonHook(t, `entity.photo = "x.png"`)
		if _, err := set.BeforeSave(context.Background(), "person", map[string]any{}, nil); err == nil {
			t.Error("a hook wrote a file property")
		}
	})
	t.Run("type without hook", func(t *testing.T) {
		set := loadPersonHook(t, `error("x")`)
		res, err := set.BeforeSave(context.Background(), "circle", map[string]any{}, nil)
		if err != nil || res.Name != "" {
			t.Errorf("res=%v err=%v", res, err)
		}
	})
}
