package lua

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// Limits of the before-save hook mode (RES-CMIRNKV, revised Option C).
const (
	// HookDeadline bounds one hook call. gopher-lua checks it between
	// instructions, and the hook mode removes the library calls that run
	// long inside one instruction (the Lua pattern functions).
	HookDeadline = 20 * time.Millisecond
	// MaxHookString caps every string passed into a hook, every helper
	// result and every string a hook returns.
	MaxHookString = 64 << 10
	// MaxHookRefusal caps the message of a refusal raised with error().
	MaxHookRefusal = 500
)

// hookRemovedGlobals are the base functions the hook mode removes on top of
// the script sandbox: environment access, the collector and module loading.
var hookRemovedGlobals = []string{"getfenv", "setfenv", "collectgarbage", "require"}

// hookRemovedStringFuncs are the Lua pattern functions. Each runs as one Go
// call that ignores the deadline and can backtrack on a crafted value.
var hookRemovedStringFuncs = []string{"find", "match", "gmatch", "gfind", "gsub"}

// HookProgram is a compiled before-save hook: the chunk and the RE2
// patterns its re.find and re.replace calls name. It holds no Lua state, so
// one program serves concurrent calls; [HookProgram.Run] builds a fresh
// state per call.
type HookProgram struct {
	name     string
	proto    *lua.FunctionProto
	patterns map[string]*regexp.Regexp
	assigns  []string
}

// HookRefusalError is a write the hook refused with error(msg). Message is
// capped at [MaxHookRefusal] characters with CR and LF removed. It is the
// operator's text and may quote a value.
type HookRefusalError struct {
	Message string
}

func (r *HookRefusalError) Error() string { return "refused by before-save hook: " + r.Message }

// ErrHookInputTooLarge reports a value over [MaxHookString] passed to a hook.
var ErrHookInputTooLarge = errors.New("value is over the before-save hook input limit")

// CompileHook parses src as a hook named name. It refuses a hook whose
// re.find or re.replace pattern is not a string literal or is not valid
// RE2, and a hook that uses `re` other than by calling those two functions.
func CompileHook(name string, src []byte) (*HookProgram, error) {
	chunk, err := parse.Parse(bytes.NewReader(src), name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	patterns, err := hookPatterns(chunk)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	proto, err := lua.Compile(chunk, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &HookProgram{name: name, proto: proto, patterns: patterns, assigns: hookAssigns(chunk)}, nil
}

// Assigns returns the property names the hook assigns as entity.<name> or
// entity["<name>"], and "*" when it assigns a key it computes.
func (p *HookProgram) Assigns() []string { return append([]string(nil), p.assigns...) }

// Run calls the hook on entity and old (nil on create). Values are strings
// or []string. It returns the table the hook left: its return value when it
// returns a table, else the `entity` global. A refusal is a [*HookRefusalError];
// an input over the cap is [ErrHookInputTooLarge]; anything else is a
// runtime error or the deadline.
func (p *HookProgram) Run(ctx context.Context, entity, old map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, HookDeadline)
	defer cancel()
	ls := p.newState()
	defer ls.Close()
	ls.SetContext(ctx)
	in, err := hookTable(ls, entity)
	if err != nil {
		return nil, err
	}
	ls.SetGlobal("entity", in)
	ls.SetGlobal("old_entity", lua.LNil)
	if old != nil {
		oldTable, oErr := hookTable(ls, old)
		if oErr != nil {
			return nil, oErr
		}
		ls.SetGlobal("old_entity", oldTable)
	}
	refusal := &hookRefusalBox{}
	ls.SetGlobal("error", ls.NewFunction(refusal.raise))
	ls.Push(ls.NewFunctionFromProto(p.proto))
	if cErr := hookPCall(ls); cErr != nil {
		return nil, refusal.classify(cErr)
	}
	out := ls.GetGlobal("entity")
	if ret, ok := ls.Get(-1).(*lua.LTable); ok {
		out = ret
	}
	return hookResult(out)
}

// hookPCall runs the pushed chunk, turning a gopher-lua panic on a full
// value stack into an error.
func hookPCall(ls *lua.LState) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("hook panicked: %v", r)
		}
	}()
	return ls.PCall(0, 1, nil)
}

// newState returns a fresh bounded state with the safe libraries, minus
// what the hook mode removes, plus the RE2 helpers.
func (p *HookProgram) newState() *lua.LState {
	ls := newBoundedState()
	openSafeLibraries(ls)
	for _, name := range hookRemovedGlobals {
		ls.SetGlobal(name, lua.LNil)
	}
	if str, ok := ls.GetGlobal(lua.StringLibName).(*lua.LTable); ok {
		for _, name := range hookRemovedStringFuncs {
			ls.SetField(str, name, lua.LNil)
		}
	}
	re := ls.NewTable()
	ls.SetField(re, "find", ls.NewFunction(p.reFind))
	ls.SetField(re, "replace", ls.NewFunction(p.reReplace))
	ls.SetGlobal("re", re)
	return ls
}

// hookRefusalBox tells a refusal raised by the hook's error() from any other
// error: the refusal is raised with a sentinel table it alone holds.
type hookRefusalBox struct {
	sentinel *lua.LTable
	message  string
}

func (b *hookRefusalBox) raise(ls *lua.LState) int {
	b.message = cleanRefusal(ls.ToStringMeta(ls.Get(1)).String())
	b.sentinel = ls.NewTable()
	ls.Error(b.sentinel, 0)
	return 0
}

func (b *hookRefusalBox) classify(err error) error {
	var apiErr *lua.ApiError
	if b.sentinel != nil && errors.As(err, &apiErr) && apiErr.Object == b.sentinel {
		return &HookRefusalError{Message: b.message}
	}
	return err
}

// cleanRefusal strips CR and LF from msg and caps it at [MaxHookRefusal]
// characters.
func cleanRefusal(msg string) string {
	msg = strings.NewReplacer("\r", " ", "\n", " ").Replace(msg)
	if r := []rune(msg); len(r) > MaxHookRefusal {
		msg = string(r[:MaxHookRefusal])
	}
	return msg
}

// hookTable converts a map of string or []string values to a Lua table.
func hookTable(ls *lua.LState, values map[string]any) (*lua.LTable, error) {
	t := ls.CreateTable(0, len(values))
	for k, v := range values {
		switch val := v.(type) {
		case string:
			if len(val) > MaxHookString {
				return nil, fmt.Errorf("%w: %s", ErrHookInputTooLarge, k)
			}
			t.RawSetString(k, lua.LString(val))
		case []string:
			list := ls.CreateTable(len(val), 0)
			for _, s := range val {
				if len(s) > MaxHookString {
					return nil, fmt.Errorf("%w: %s", ErrHookInputTooLarge, k)
				}
				list.Append(lua.LString(s))
			}
			t.RawSetString(k, list)
		default:
			return nil, fmt.Errorf("hook input %s: unsupported %T", k, v)
		}
	}
	return t, nil
}

// hookResult converts the hook's output table to string and []string values.
func hookResult(v lua.LValue) (map[string]any, error) {
	t, ok := v.(*lua.LTable)
	if !ok {
		return nil, fmt.Errorf("hook left entity as %s, not a table", v.Type())
	}
	out := map[string]any{}
	var err error
	t.ForEach(func(k, val lua.LValue) {
		if err != nil {
			return
		}
		key, isStr := k.(lua.LString)
		if !isStr {
			err = fmt.Errorf("hook set a %s key; property names are strings", k.Type())
			return
		}
		out[string(key)], err = hookOutValue(string(key), val)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func hookOutValue(key string, v lua.LValue) (any, error) {
	if list, ok := v.(*lua.LTable); ok {
		n := list.Len()
		vals := make([]string, 0, n)
		for i := 1; i <= n; i++ {
			s, err := hookScalar(key, list.RawGetInt(i))
			if err != nil {
				return nil, err
			}
			vals = append(vals, s)
		}
		return vals, nil
	}
	return hookScalar(key, v)
}

func hookScalar(key string, v lua.LValue) (string, error) {
	var s string
	switch val := v.(type) {
	case lua.LString:
		s = string(val)
	case lua.LNumber, lua.LBool:
		s = val.String()
	default:
		return "", fmt.Errorf("hook set %s to a %s; use a string, number, boolean or list", key, v.Type())
	}
	if len(s) > MaxHookString {
		return "", fmt.Errorf("hook set %s to a value over %d bytes", key, MaxHookString)
	}
	return s, nil
}

// reFind is re.find(s, pattern): the first match and its submatches, or nil.
func (p *HookProgram) reFind(ls *lua.LState) int {
	s, re := p.reArgs(ls)
	m := re.FindStringSubmatch(s)
	if m == nil {
		ls.Push(lua.LNil)
		return 1
	}
	for _, part := range m {
		ls.Push(lua.LString(part))
	}
	return len(m)
}

// reReplace is re.replace(s, pattern, repl): every match of pattern in s
// replaced by repl, which may name submatches as $1 or ${name}.
func (p *HookProgram) reReplace(ls *lua.LState) int {
	s, re := p.reArgs(ls)
	repl := ls.CheckString(3)
	if len(repl) > MaxHookString {
		ls.RaiseError("re.replace: replacement over %d bytes", MaxHookString)
	}
	out := re.ReplaceAllString(s, repl)
	if len(out) > MaxHookString {
		ls.RaiseError("re.replace: result over %d bytes", MaxHookString)
	}
	ls.Push(lua.LString(out))
	return 1
}

func (p *HookProgram) reArgs(ls *lua.LState) (string, *regexp.Regexp) {
	s := ls.CheckString(1)
	pattern := ls.CheckString(2)
	if len(s) > MaxHookString {
		ls.RaiseError("re: subject over %d bytes", MaxHookString)
	}
	re, ok := p.patterns[pattern]
	if !ok {
		ls.RaiseError("re: pattern %q was not compiled at load; patterns must be string literals", pattern)
	}
	return s, re
}

// hookREFuncs are the helpers a hook may call on `re`.
var hookREFuncs = map[string]bool{"find": true, "replace": true}

// hookPatterns compiles the literal pattern of every re.find and re.replace
// call in chunk, and refuses any other use of the name `re`.
func hookPatterns(chunk []ast.Stmt) (map[string]*regexp.Regexp, error) {
	patterns := map[string]*regexp.Regexp{}
	allowed := map[*ast.IdentExpr]bool{}
	var firstErr error
	walkAST(reflect.ValueOf(chunk), func(n any) {
		call, ok := n.(*ast.FuncCallExpr)
		if !ok || firstErr != nil {
			return
		}
		ident, fn := reCallee(call)
		if ident == nil {
			return
		}
		allowed[ident] = true
		if !hookREFuncs[fn] {
			firstErr = fmt.Errorf("line %d: re.%s is not a helper; use re.find or re.replace", call.Line(), fn)
			return
		}
		firstErr = compileLiteral(call, fn, patterns)
	})
	if firstErr != nil {
		return nil, firstErr
	}
	walkAST(reflect.ValueOf(chunk), func(n any) {
		if id, ok := n.(*ast.IdentExpr); ok && id.Value == "re" && !allowed[id] && firstErr == nil {
			firstErr = fmt.Errorf("line %d: re may only be called as re.find(s, \"pattern\") "+
				"or re.replace(s, \"pattern\", repl)", id.Line())
		}
	})
	return patterns, firstErr
}

func compileLiteral(call *ast.FuncCallExpr, fn string, patterns map[string]*regexp.Regexp) error {
	if len(call.Args) < 2 {
		return fmt.Errorf("line %d: re.%s needs a subject and a pattern", call.Line(), fn)
	}
	lit, ok := call.Args[1].(*ast.StringExpr)
	if !ok {
		return fmt.Errorf("line %d: re.%s pattern must be a string literal", call.Line(), fn)
	}
	re, err := regexp.Compile(lit.Value)
	if err != nil {
		return fmt.Errorf("line %d: re.%s pattern: %w", call.Line(), fn, err)
	}
	patterns[lit.Value] = re
	return nil
}

// reCallee returns the `re` identifier and the field name when call is
// re.<name>(...), and nil otherwise.
func reCallee(call *ast.FuncCallExpr) (ident *ast.IdentExpr, field string) {
	get, ok := call.Func.(*ast.AttrGetExpr)
	if !ok {
		return nil, ""
	}
	obj, ok := get.Object.(*ast.IdentExpr)
	if !ok || obj.Value != "re" {
		return nil, ""
	}
	key, ok := get.Key.(*ast.StringExpr)
	if !ok {
		return nil, ""
	}
	return obj, key.Value
}

// hookAssigns lists the keys chunk assigns on the `entity` global. It adds
// "*" when the chunk returns a value or uses `entity` other than by field.
func hookAssigns(chunk []ast.Stmt) []string {
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	objects := map[*ast.IdentExpr]bool{}
	walkAST(reflect.ValueOf(chunk), func(n any) {
		if get, ok := n.(*ast.AttrGetExpr); ok {
			if obj, isIdent := get.Object.(*ast.IdentExpr); isIdent {
				objects[obj] = true
			}
		}
	})
	walkAST(reflect.ValueOf(chunk), func(n any) {
		if id, ok := n.(*ast.IdentExpr); ok && id.Value == "entity" && !objects[id] {
			add("*")
		}
		if ret, ok := n.(*ast.ReturnStmt); ok && len(ret.Exprs) > 0 {
			add("*")
		}
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return
		}
		for _, lhs := range assign.Lhs {
			get, isGet := lhs.(*ast.AttrGetExpr)
			if !isGet {
				continue
			}
			if obj, isIdent := get.Object.(*ast.IdentExpr); !isIdent || obj.Value != "entity" {
				continue
			}
			if key, isStr := get.Key.(*ast.StringExpr); isStr {
				add(key.Value)
			} else {
				add("*")
			}
		}
	})
	return names
}

// walkAST calls visit on every node pointer reachable from v.
func walkAST(v reflect.Value, visit func(any)) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		visit(v.Interface())
		walkAST(v.Elem(), visit)
	case reflect.Interface:
		if !v.IsNil() {
			walkAST(v.Elem(), visit)
		}
	case reflect.Slice:
		for i := range v.Len() {
			walkAST(v.Index(i), visit)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				walkAST(v.Field(i), visit)
			}
		}
	default:
	}
}
