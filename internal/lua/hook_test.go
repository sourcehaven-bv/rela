package lua_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/lua"
)

func compileHook(t *testing.T, src string) *lua.HookProgram {
	t.Helper()
	p, err := lua.CompileHook("hook.lua", []byte(src))
	if err != nil {
		t.Fatalf("CompileHook: %v", err)
	}
	return p
}

func TestHook_ChangesAndUnsets(t *testing.T) {
	p := compileHook(t, `
entity.email = string.lower(entity.email)
entity.tags[#entity.tags + 1] = "seen"
entity.drop = nil
entity.count = 3
`)
	out, err := p.Run(context.Background(),
		map[string]any{"email": "A@B.NL", "tags": []string{"x"}, "drop": "y"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out["email"] != "a@b.nl" || out["count"] != "3" {
		t.Errorf("out = %#v", out)
	}
	if tags, _ := out["tags"].([]string); len(tags) != 2 || tags[1] != "seen" {
		t.Errorf("tags = %#v", out["tags"])
	}
	if _, ok := out["drop"]; ok {
		t.Errorf("drop should be absent: %#v", out)
	}
}

func TestHook_OldEntityAndReturnedTable(t *testing.T) {
	p := compileHook(t, `
if old_entity == nil then return {state = "new"} end
return {state = "was " .. old_entity.state}
`)
	out, err := p.Run(context.Background(), map[string]any{}, nil)
	if err != nil || out["state"] != "new" {
		t.Fatalf("create: %#v %v", out, err)
	}
	out, err = p.Run(context.Background(), map[string]any{}, map[string]any{"state": "open"})
	if err != nil || out["state"] != "was open" {
		t.Fatalf("update: %#v %v", out, err)
	}
}

func TestHook_NoLeakBetweenCalls(t *testing.T) {
	p := compileHook(t, `
local seen = {}
if leaked_global then seen[#seen+1] = "global" end
if string.leaked then seen[#seen+1] = "string" end
if table.leaked then seen[#seen+1] = "table" end
if math.leaked then seen[#seen+1] = "math" end
if ("x").leaked2 then seen[#seen+1] = "metatable" end
entity.seen = table.concat(seen, ",")
leaked_global = true
string.leaked = true
table.leaked = true
math.leaked = true
string.leaked2 = true
`)
	for i := range 2 {
		out, err := p.Run(context.Background(), map[string]any{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if out["seen"] != "" {
			t.Fatalf("call %d saw values from an earlier call: %v", i+1, out["seen"])
		}
	}
}

func TestHook_RemovedFunctionsAreNil(t *testing.T) {
	names := []string{
		"getfenv", "setfenv", "collectgarbage", "require", "load", "loadstring", "dofile", "loadfile",
		"string.find", "string.match", "string.gmatch", "string.gfind", "string.gsub", "io", "os", "debug",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			p := compileHook(t, "entity.v = tostring("+name+" == nil)")
			out, err := p.Run(context.Background(), map[string]any{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if out["v"] != "true" {
				t.Errorf("%s is not nil", name)
			}
		})
	}
	p := compileHook(t, `entity.v = tostring(("abc").find == nil)`)
	out, err := p.Run(context.Background(), map[string]any{}, nil)
	if err != nil || out["v"] != "true" {
		t.Errorf("string metatable still reaches find: %#v %v", out, err)
	}
}

func TestHook_RE2Helpers(t *testing.T) {
	p := compileHook(t, `
entity.slug = re.replace(string.lower(entity.title), "[^a-z0-9]+", "-")
local all, user = re.find(entity.email, "^([^@]+)@")
entity.user = user
entity.miss = tostring(re.find("abc", "z"))
`)
	out, err := p.Run(context.Background(), map[string]any{"title": "Hello, World", "email": "jo@x.nl"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out["slug"] != "hello-world" || out["user"] != "jo" || out["miss"] != "nil" {
		t.Errorf("out = %#v", out)
	}
}

func TestCompileHook_RefusesNonLiteralPatterns(t *testing.T) {
	cases := map[string]string{
		"variable pattern": `local p = "a" entity.x = re.replace(entity.x, p, "")`,
		"concatenation":    `entity.x = re.find(entity.x, "a" .. "b")`,
		"bad RE2":          `entity.x = re.find(entity.x, "(")`,
		"alias of re":      `local r = re entity.x = r.find(entity.x, "a")`,
		"unknown helper":   `entity.x = re.split(entity.x, "a")`,
		"syntax error":     `entity.x = `,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := lua.CompileHook("h.lua", []byte(src)); err == nil {
				t.Errorf("compiled %q", src)
			}
		})
	}
}

func TestHook_Refusal(t *testing.T) {
	p := compileHook(t, `error("bad\r\nvalue " .. string.rep("x", 600))`)
	_, err := p.Run(context.Background(), map[string]any{}, nil)
	var refusal *lua.HookRefusalError
	if !errors.As(err, &refusal) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if strings.ContainsAny(refusal.Message, "\r\n") || len([]rune(refusal.Message)) != lua.MaxHookRefusal {
		t.Errorf("message not cleaned: %q (%d)", refusal.Message, len(refusal.Message))
	}
}

func TestHook_RuntimeErrorIsNotARefusal(t *testing.T) {
	cases := map[string]string{
		"nil index":      `local t = nil; entity.x = t.y`,
		"caught refusal": `pcall(error, "no"); local t = nil; entity.x = t.y`,
		"bad value":      `entity.x = function() end`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := compileHook(t, src).Run(context.Background(), map[string]any{}, nil)
			var refusal *lua.HookRefusalError
			if err == nil || errors.As(err, &refusal) {
				t.Errorf("err = %v, want a runtime error", err)
			}
		})
	}
}

func TestHook_BusyLoopEndsAtDeadline(t *testing.T) {
	p := compileHook(t, `while true do end`)
	start := time.Now()
	_, err := p.Run(context.Background(), map[string]any{}, nil)
	if err == nil {
		t.Fatal("busy loop returned no error")
	}
	if took := time.Since(start); took > 20*lua.HookDeadline {
		t.Errorf("took %v", took)
	}
}

func TestHook_InputOverCapRefused(t *testing.T) {
	p := compileHook(t, `entity.x = "y"`)
	big := strings.Repeat("a", lua.MaxHookString+1)
	for name, in := range map[string]map[string]any{
		"scalar": {"v": big},
		"list":   {"v": []string{"ok", big}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := p.Run(context.Background(), in, nil)
			if !errors.Is(err, lua.ErrHookInputTooLarge) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestHook_REResultCapped(t *testing.T) {
	p := compileHook(t, `entity.x = re.replace(entity.x, "a", string.rep("b", 1000))`)
	in := map[string]any{"x": strings.Repeat("a", 1000)}
	if _, err := p.Run(context.Background(), in, nil); err == nil {
		t.Error("re.replace returned a result over the cap")
	}
}

func TestHook_Assigns(t *testing.T) {
	cases := map[string]struct {
		src  string
		want string
	}{
		"fields":   {`entity.a = 1 entity["b"] = 2`, "a,b"},
		"computed": {`local k = "a" entity[k] = 1`, "*"},
		"returns":  {`return {a = 1}`, "*"},
		"aliased":  {`local e = entity e.a = 1`, "*"},
		"none":     {`local x = entity.a`, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := strings.Join(compileHook(t, tc.src).Assigns(), ",")
			if got != tc.want {
				t.Errorf("Assigns = %q, want %q", got, tc.want)
			}
		})
	}
}

func BenchmarkHookRun(b *testing.B) {
	p, err := lua.CompileHook("bench.lua", []byte(`
entity.email = string.lower(entity.email)
entity.slug = re.replace(string.lower(entity.title), "[^a-z0-9]+", "-")
if entity.slug == "" then error("title is empty") end
`))
	if err != nil {
		b.Fatal(err)
	}
	in := map[string]any{"email": "Jo@Example.NL", "title": "A Normal Title"}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := p.Run(context.Background(), in, nil); err != nil {
			b.Fatal(err)
		}
	}
}
