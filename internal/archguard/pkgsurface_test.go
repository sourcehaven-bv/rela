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

// closureAllow is one internal package the pkg/ surface may reach, and
// why. Types, when set, limits it to those type names.
type closureAllow struct {
	reason string
	types  []string
}

// pkgClosureAllowlist pins every internal package whose named types the
// exported surface of pkg/ reaches, through any path. Stdlib and
// third-party types are always allowed. It may only shrink.
var pkgClosureAllowlist = map[string]closureAllow{
	modulePath + "/internal/entity": {reason: "entity.Warning, a value type in write responses"},
	modulePath + "/internal/metamodel": {reason: "the schema, which is not a secret and is " +
		"served to every client"},
	modulePath + "/internal/dataentryconfig": {reason: "data-entry.yaml behind uihost/uiconf.Config; " +
		"configuration, not a collaborator"},
	modulePath + "/internal/actionproposal": {reason: "proposal value types in apiwire responses"},
	modulePath + "/internal/ingestspec":     {reason: "ingest spec values in data-entry.yaml"},
	modulePath + "/internal/git": {reason: "the git: section of data-entry.yaml",
		types: []string{"Config"}},
}

// secretFieldAllowlist pins exported string fields of the closure whose
// name says they hold a secret, by package path, type and field. It may
// only shrink.
var secretFieldAllowlist = map[string]string{
	modulePath + "/internal/git.Config.Token": "TKT-SSI1H7W: the git token still lives in " +
		"data-entry.yaml; moving it to the secret store removes this entry",
}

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
	apiwireV1 + ".ResourceIdentifier.Meta":    jsonValues,
	apiwireV1 + ".Template.Properties":        jsonValues,
	apiwireV1 + ".ViewEntity.Props":           jsonValues,
	apiwireV1 + ".ViewRow.Props":              jsonValues,
}

// apiwireV1 is the JSON wire package, whose any fields hold decoded JSON.
const apiwireV1 = modulePath + "/pkg/apiwire/v1"

// jsonValues is why a wire field may hold any.
const jsonValues = "JSON wire values whose type the schema or the client decides at run time"

// secretWords mark a field name as one that holds a secret.
var secretWords = []string{"token", "secret", "password", "passwd", "credential", "apikey"}

// surfaceCheck checks the exported surface of pkg packages against an
// allowlist. Reached records the allowlisted packages the walk reached.
type surfaceCheck struct {
	binder  *types.Signature
	allow   map[string]closureAllow
	secrets map[string]string
	anys    map[string]string
	reached map[string]bool
	used    map[string]bool
}

// newSurfaceCheck builds a check whose binder shape uses ctx as
// context.Context.
func newSurfaceCheck(ctx types.Type, allow map[string]closureAllow, secrets, anys map[string]string) *surfaceCheck {
	errType := types.Universe.Lookup("error").Type()
	binder := types.NewSignatureType(nil, nil, nil,
		types.NewTuple(types.NewParam(0, nil, "", ctx)),
		types.NewTuple(types.NewParam(0, nil, "", ctx), types.NewParam(0, nil, "", errType)), false)
	return &surfaceCheck{
		binder: binder, allow: allow, secrets: secrets, anys: anys,
		reached: map[string]bool{}, used: map[string]bool{},
	}
}

// check returns a violation for every forbidden type the exported surface
// of pkg reaches.
func (c *surfaceCheck) check(pkg *types.Package) []string {
	var out []string
	var root types.Object
	w := newTypeWalker(func(h typeHit) bool {
		where := pkg.Path() + "." + root.Name()
		if h.owner != nil {
			where = typeNameString(h.owner) + " via " + where
		}
		v, descend := c.hit(h, pkg)
		if v != "" {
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
	if sig, ok := h.typ.(*types.Signature); ok && types.Identical(sig, c.binder) {
		return "func(context.Context) (context.Context, error) is the identity binder shape", true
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
	allow, ok := c.allow[path]
	if !ok || (allow.types != nil && !slices.Contains(allow.types, tn.Name())) {
		return "reaches " + typeNameString(tn) + ", which is not in pkgClosureAllowlist", false
	}
	c.reached[path] = true
	return "", true
}

// forbiddenAny reports an any in an exported result or field under pkg/
// that anyFieldAllowlist does not name.
func (c *surfaceCheck) forbiddenAny(h typeHit, root *types.Package) bool {
	iface, ok := h.typ.(*types.Interface)
	if !ok || !iface.Empty() || (h.site != siteResult && h.site != siteField) {
		return false
	}
	return inPkgTree(h.owner, root) && !c.allowed(c.anys, h)
}

// secretField reports a string field whose name says it holds a secret.
func (c *surfaceCheck) secretField(h typeHit) string {
	name := strings.ToLower(h.field.Name())
	if !slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(name, w) }) {
		return ""
	}
	if !types.Identical(h.field.Type().Underlying(), types.Typ[types.String]) {
		return ""
	}
	if c.allowed(c.secrets, h) {
		return ""
	}
	return "field " + fieldKey(h) + " holds a secret, which is not in secretFieldAllowlist"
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
		if pkgClosureAllowlist[path].reason == "" {
			t.Errorf("%s: pkgClosureAllowlist entry has no reason", path)
		}
		if !c.reached[path] {
			t.Errorf("%s: pkg/ no longer reaches it; remove it from pkgClosureAllowlist", path)
		}
	}
	for name, list := range map[string]map[string]string{
		"secretFieldAllowlist": secretFieldAllowlist, "anyFieldAllowlist": anyFieldAllowlist,
	} {
		for _, key := range sortedKeys(list) {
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
