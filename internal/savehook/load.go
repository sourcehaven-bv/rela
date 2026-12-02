// Package savehook loads the `hooks:` key of flows.yaml and runs a before-save
// hook on an entity (RES-CMIRNKV, revised Option C). A hook is a Lua file under
// scripts/ that runs in the hook mode of internal/lua: no rela bindings, no
// capabilities, a fresh state per call and a 20 ms deadline. It may change the
// proposed values or refuse the write. The entitymanager write path calls it
// outside any store transaction; cascade writes skip it.
package savehook

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// FileName is the file the `hooks:` key lives in.
const FileName = "flows.yaml"

// scriptsDir is the only directory a hook file may live in.
const scriptsDir = "scripts/"

// Files reads project files by project-relative path.
type Files interface {
	Load(ctx context.Context, name string) ([]byte, error)
}

// Error lists every problem that stops `hooks:` from loading.
type Error struct {
	Problems []string
}

func (e *Error) Error() string {
	return FileName + ": " + strings.Join(e.Problems, "; ")
}

// rawFile is the part of flows.yaml this package reads.
type rawFile struct {
	Hooks yaml.Node `yaml:"hooks"`
}

// rawHookKeys are the keys a hook entry may hold.
var rawHookKeys = map[string]bool{"script": true, "description": true}

// refusedHookKeys are keys a script entry elsewhere may hold that a hook
// may not: the hook mode has no capabilities and never bypasses the ACL.
var refusedHookKeys = map[string]string{ //nolint:gosec // G101: config key names, not credentials
	"capabilities":     "a before-save hook has no capabilities",
	"allow_acl_bypass": "a before-save hook reads nothing, so it has no ACL to bypass",
}

// Parse loads the `hooks:` key of flows.yaml from data, reading each hook
// file through files. It returns nil when data declares no hooks, and the
// warnings a valid configuration still deserves. policy may be nil (no
// acl.yaml).
//
// Nil: meta and files are rejected.
func Parse(ctx context.Context, data []byte, meta *metamodel.Metamodel, policy *acl.Policy,
	files Files) (*Set, []string, error) {
	if meta == nil || files == nil {
		return nil, nil, errors.New("savehook: Parse requires a metamodel and a file reader")
	}
	var raw rawFile
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, nil, &Error{Problems: []string{err.Error()}}
	}
	if raw.Hooks.Kind == 0 {
		return nil, nil, nil
	}
	l := &loader{ctx: ctx, meta: meta, policy: policy, files: files, set: &Set{meta: meta, hooks: map[string]*hook{}}}
	l.hooks(&raw.Hooks)
	if len(l.problems) > 0 {
		sort.Strings(l.problems)
		return nil, nil, &Error{Problems: l.problems}
	}
	sort.Strings(l.warnings)
	if len(l.set.hooks) == 0 {
		return nil, l.warnings, nil
	}
	return l.set, l.warnings, nil
}

type loader struct {
	ctx      context.Context //nolint:containedctx // one Parse call
	meta     *metamodel.Metamodel
	policy   *acl.Policy
	files    Files
	set      *Set
	problems []string
	warnings []string
}

func (l *loader) add(key, format string, args ...any) {
	l.problems = append(l.problems, key+": "+fmt.Sprintf(format, args...))
}

func (l *loader) hooks(n *yaml.Node) {
	if n.Kind != yaml.MappingNode {
		l.add("hooks", "must be a mapping of entity type to hook")
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		typ := n.Content[i].Value
		key := "hooks." + typ
		canon, ok := l.entityType(key, typ)
		if !ok {
			continue
		}
		if _, dup := l.set.hooks[canon]; dup {
			l.add(key, "a second hook for %q; a type has at most one", canon)
			continue
		}
		if h := l.hook(key, canon, n.Content[i+1]); h != nil {
			l.set.hooks[canon] = h
		}
	}
}

func (l *loader) entityType(key, typ string) (string, bool) {
	if entity.IsManagedName(typ) {
		l.add(key, "%q is managed by rela; a hook cannot run on it", typ)
		return "", false
	}
	if slices.ContainsFunc(metamodel.AbstractTypes(l.meta), func(a metamodel.AbstractType) bool {
		return a.Name == typ
	}) {

		l.add(key, "%q is abstract and stores no entities; name a concrete type", typ)
		return "", false
	}
	canon := l.meta.ResolveAlias(typ)
	if _, ok := l.meta.GetEntityDef(canon); !ok {
		l.add(key, "unknown entity type %q", typ)
		return "", false
	}
	return canon, true
}

func (l *loader) hook(key, typ string, n *yaml.Node) *hook {
	if n.Kind != yaml.MappingNode {
		l.add(key, "must be a mapping with script:")
		return nil
	}
	var script string
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		if why, refused := refusedHookKeys[k]; refused {
			l.add(key+"."+k, "not allowed: %s", why)
			continue
		}
		if !rawHookKeys[k] {
			l.add(key+"."+k, "unknown key")
			continue
		}
		if k == "script" {
			script = n.Content[i+1].Value
		}
	}
	if script == "" {
		l.add(key+".script", "is required: the Lua file under %s", scriptsDir)
		return nil
	}
	prog := l.compile(key+".script", script)
	if prog == nil {
		return nil
	}
	l.warnFieldRules(key, typ, prog.Assigns())
	return &hook{name: strings.TrimPrefix(path.Clean(script), scriptsDir), typ: typ, prog: prog}
}

func (l *loader) compile(key, script string) *lua.HookProgram {
	clean := path.Clean(script)
	if path.IsAbs(script) || strings.Contains(script, "..") || !strings.HasPrefix(clean, scriptsDir) ||
		path.Ext(clean) != ".lua" {

		l.add(key, "%q must be a .lua file under %s", script, scriptsDir)
		return nil
	}
	src, err := l.files.Load(l.ctx, clean)
	if err != nil {
		l.add(key, "cannot read %q: %v", clean, err)
		return nil
	}
	prog, err := lua.CompileHook(clean, src)
	if err != nil {
		l.add(key, "does not compile: %v", err)
		return nil
	}
	return prog
}

// warnFieldRules warns when the hook may assign a property some role's
// `fields:` block for typ does not list: the hook's change is a system
// write and passes the field gate the caller's own write would meet.
func (l *loader) warnFieldRules(key, typ string, assigns []string) {
	if l.policy == nil || len(assigns) == 0 {
		return
	}
	for _, roleName := range slices.Sorted(maps.Keys(l.policy.Roles)) {
		grants, ok := l.policy.Roles[roleName].Fields[typ]
		if !ok {
			continue
		}
		for _, prop := range assigns {
			if prop != "*" && slices.ContainsFunc(grants, func(g acl.FieldGrant) bool { return g.Field == prop }) {
				continue
			}
			l.warnings = append(l.warnings, fmt.Sprintf(
				"%s: the hook may assign %s, which role %q may not write under acl.yaml fields:; "+
					"a hook's change passes the field gate", key, describeAssign(prop), roleName))
		}
	}
}

func describeAssign(prop string) string {
	if prop == "*" {
		return "a property it computes"
	}
	return fmt.Sprintf("%q", prop)
}
