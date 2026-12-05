package archguard

import (
	"go/types"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The public packages under pkg/ are the only part of rela the UI module
// and external hosts may import (DEC-QN21QLD). Their exported surface must
// not hand out a collaborator: a store, an ACL evaluator, a reader, a
// search index, the entity manager, the wiring or an identity binder.
// Each of these would let UI code bypass row gating or forge identity.
// Identity travels on ctx only after rela binds it at its own edge, so no
// pkg option takes a function that binds it.

// closureAllow is one internal package the pkg/ surface may reach, why,
// and the names of the types in it that it may reach.
type closureAllow struct {
	reason string
	types  []string
}

// secretFieldAllowlist pins exported fields of the closure whose name says
// they hold a secret and whose type holds text, by package path, type and
// field. It may only shrink.
var secretFieldAllowlist = map[string]string{
	modulePath + "/pkg/relaapp.SettingsView.Secrets":     secretNames,
	modulePath + "/pkg/relaapp.SettingsView.FileSecrets": secretNames,
	modulePath + "/internal/metamodel.Capabilities.Secrets": "the names of the secrets a script " +
		"may read, declared in the schema, never their values",
	modulePath + "/internal/metamodel.Capabilities.Tokens": "the names of the tokens a script " +
		"may use, declared in the schema, never their values",
}

// secretNames is why a settings field may say secret: it lists the names
// of secrets, never their values.
const secretNames = "the names of the project's secrets for a settings screen, never their values"

// anyFieldAllowlist pins exported fields under pkg/ that hold any, by
// package path, type and field. It may only shrink.
var anyFieldAllowlist = map[string]string{
	apiwireV1 + ".BatchEntity.Properties":     jsonValues,
	apiwireV1 + ".BatchMessage.Props":         jsonValues,
	apiwireV1 + ".ChannelSessionButton.Props": jsonValues,
	apiwireV1 + ".DashboardCardValue.Value":   jsonValues,
	apiwireV1 + ".DashboardRow.Properties":    jsonValues,
	apiwireV1 + ".EditMessageRequest.Props":   jsonValues,
	apiwireV1 + ".Entity.Properties":          jsonValues,
	apiwireV1 + ".EphemeralMessage.Props":     jsonValues,
	apiwireV1 + ".Message.Props":              jsonValues,
	apiwireV1 + ".PostMessageRequest.Props":   jsonValues,
	apiwireV1 + ".RelationCreated.Meta":       jsonValues,
	apiwireV1 + ".ResourceIdentifier.Meta":    jsonValues,
	apiwireV1 + ".Template.Properties":        jsonValues,
	apiwireV1 + ".ViewEntity.Props":           jsonValues,
	apiwireV1 + ".ViewRow.Props":              jsonValues,
	viewhashPkg + ".Entity.Properties":        propertyValues,
	viewhashPkg + ".Relation.Properties":      propertyValues,
}

// viewhashPkg is the public view hash, whose input rows carry property values.
const viewhashPkg = modulePath + "/pkg/viewhash"

// propertyValues is why a hash input may hold any: the hash normalizes every
// value type a store or a JSON decoder produces, and the schema decides which.
const propertyValues = "property values of any type a store or JSON decoder produces; the hash normalizes them"

// apiwireV1 is the JSON wire package, whose any fields hold decoded JSON.
const apiwireV1 = modulePath + "/pkg/apiwire/v1"

// jsonValues is why a wire field may hold any.
const jsonValues = "JSON wire values whose type the schema or the client decides at run time"

// secretWords mark a field name as one that holds a secret.
var secretWords = []string{"token", "secret", "password", "passwd", "credential", "apikey"}

// surfaceCheck checks the exported surface of pkg packages against its
// allowlists. Used records every allowlist entry the walk relied on.
type surfaceCheck struct {
	ctx     types.Type
	allow   map[string]closureAllow
	secrets map[string]string
	anys    map[string]string
	used    map[string]bool
}

// newSurfaceCheck builds a check that treats ctx as context.Context.
func newSurfaceCheck(ctx types.Type, allow map[string]closureAllow, secrets, anys map[string]string) *surfaceCheck {
	return &surfaceCheck{ctx: ctx, allow: allow, secrets: secrets, anys: anys, used: map[string]bool{}}
}

// check returns a violation for every forbidden type the exported surface
// of pkg reaches.
func (c *surfaceCheck) check(pkg *types.Package) []string {
	var out []string
	said := map[string]bool{}
	var root types.Object
	w := newTypeWalker(func(h typeHit) bool {
		where := pkg.Path() + "." + root.Name()
		if h.owner != nil {
			where = typeNameString(h.owner) + " via " + where
		}
		v, descend := c.hit(h, pkg)
		if v != "" && !said[where+v] {
			said[where+v] = true
			out = append(out, where+": "+v)
		}
		return descend
	})
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		root = scope.Lookup(name)
		if !root.Exported() {
			continue
		}
		site := siteOther
		if _, ok := root.(*types.Var); ok {
			site = siteField
		}
		w.walk(root.Type(), site, nil)
	}
	return out
}

// hit judges one reached type: the violation it is, if any, and whether
// the walk descends into it.
func (c *surfaceCheck) hit(h typeHit, root *types.Package) (violation string, descend bool) {
	if sig, ok := h.typ.(*types.Signature); ok && c.binds(sig) {
		return "a func from context.Context to context.Context can bind an identity", true
	}
	if c.forbiddenAny(h, root) {
		return "any in exported " + describeSite(h) + " hides what the value is", true
	}
	if h.field != nil && h.owner != nil && h.typ == h.field.Type() {
		if v := c.secretField(h); v != "" {
			return v, true
		}
	}
	tn := namedObj(h.typ)
	if tn == nil || tn.Pkg() == nil {
		return "", true
	}
	path := tn.Pkg().Path()
	switch {
	case within(path, modulePath+"/pkg"):
		return "", true
	case isStdlib(path) || !within(path, modulePath):
		return "", false
	}
	if !slices.Contains(c.allow[path].types, tn.Name()) {
		return "reaches " + typeNameString(tn) + ", which is not in pkgClosureAllowlist", false
	}
	c.used[typeNameString(tn)] = true
	return "", true
}

// binds reports whether sig takes a context.Context and returns one, the
// shape of a function that could attach an identity to ctx.
func (c *surfaceCheck) binds(sig *types.Signature) bool {
	has := func(tup *types.Tuple) bool {
		for v := range tup.Variables() {
			if types.Identical(v.Type(), c.ctx) {
				return true
			}
		}
		return false
	}
	return has(sig.Params()) && has(sig.Results())
}

// forbiddenAny reports an empty interface, or a named type over one, in an
// exported result or field under pkg/ that anyFieldAllowlist does not
// name. The named case is judged at every use, since the walker expands a
// named type only once.
func (c *surfaceCheck) forbiddenAny(h typeHit, root *types.Package) bool {
	if h.site != siteResult && h.site != siteField {
		return false
	}
	iface, ok := types.Unalias(h.typ).Underlying().(*types.Interface)
	if !ok || !iface.Empty() {
		return false
	}
	return inPkgTree(h.owner, root) && !c.allowed(c.anys, h)
}

// secretField reports a field whose name says it holds a secret and whose
// type holds text: a string or []byte, or a pointer or container of one.
func (c *surfaceCheck) secretField(h typeHit) string {
	name := strings.ToLower(h.field.Name())
	if !slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(name, w) }) {
		return ""
	}
	if !holdsText(h.field.Type()) {
		return ""
	}
	if c.allowed(c.secrets, h) {
		return ""
	}
	return "field " + fieldKey(h) + " holds a secret, which is not in secretFieldAllowlist"
}

// holdsText reports whether t is a string or []byte, or a pointer, slice,
// array or map whose elements are.
func holdsText(t types.Type) bool {
	for {
		switch u := t.Underlying().(type) {
		case *types.Basic:
			return u.Info()&types.IsString != 0
		case *types.Slice:
			if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Byte {
				return true
			}
			t = u.Elem()
		case *types.Pointer:
			t = u.Elem()
		case *types.Array:
			t = u.Elem()
		case *types.Map:
			t = u.Elem()
		default:
			return false
		}
	}
}

// allowed reports whether the field of h is in list, and records its use.
func (c *surfaceCheck) allowed(list map[string]string, h typeHit) bool {
	if h.field == nil || h.owner == nil {
		return false
	}
	key := fieldKey(h)
	if _, ok := list[key]; !ok {
		return false
	}
	c.used[key] = true
	return true
}

// fieldKey names the field of h by package path, type and field.
func fieldKey(h typeHit) string {
	return typeNameString(h.owner) + "." + h.field.Name()
}

// inPkgTree reports whether owner, or the root package when owner is nil,
// is under pkg/.
func inPkgTree(owner *types.TypeName, root *types.Package) bool {
	if owner == nil {
		return within(root.Path(), modulePath+"/pkg")
	}
	return within(owner.Pkg().Path(), modulePath+"/pkg")
}

// typeNameString is the package path and name of tn.
func typeNameString(tn *types.TypeName) string {
	return tn.Pkg().Path() + "." + tn.Name()
}

func TestPkgSignaturesNameNoCollaborators(t *testing.T) {
	t.Parallel()
	imp, pkgs := pkgImporter(t)
	ctxPkg, err := imp.Import("context")
	if err != nil {
		t.Fatal(err)
	}
	c := newSurfaceCheck(ctxPkg.Scope().Lookup("Context").Type(), pkgClosureAllowlist,
		secretFieldAllowlist, anyFieldAllowlist)
	for _, path := range pkgs {
		pkg, err := imp.Import(path)
		if err != nil {
			t.Fatalf("import %s: %v", path, err)
		}
		for _, v := range c.check(pkg) {
			t.Error(v)
		}
	}
	for _, path := range sortedKeys(pkgClosureAllowlist) {
		allow := pkgClosureAllowlist[path]
		if allow.reason == "" {
			t.Errorf("%s: pkgClosureAllowlist entry has no reason", path)
		}
		for _, name := range allow.types {
			if !c.used[path+"."+name] {
				t.Errorf("%s.%s: pkg/ no longer reaches it; remove it from pkgClosureAllowlist", path, name)
			}
		}
	}
	for name, list := range map[string]map[string]string{
		"secretFieldAllowlist": secretFieldAllowlist, "anyFieldAllowlist": anyFieldAllowlist,
	} {
		for _, key := range sortedKeys(list) {
			if list[key] == "" {
				t.Errorf("%s: %s entry has no reason", key, name)
			}
			if !c.used[key] {
				t.Errorf("%s: pkg/ no longer reaches it; remove it from %s", key, name)
			}
		}
	}
}

// sortedKeys returns the keys of m in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// describeSite names where an any hit sits, for the failure message.
func describeSite(h typeHit) string {
	if h.field != nil && h.owner != nil {
		return "field " + fieldKey(h)
	}
	return "result"
}
