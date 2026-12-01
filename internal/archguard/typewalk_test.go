package archguard

import "go/types"

// typeSite is where in an API a type appears. A composite type inherits
// the site of the type that holds it, so the element of a result slice is
// a result too.
type typeSite int

const (
	siteOther typeSite = iota
	siteParam
	siteResult
	siteField
)

// typeHit is one type a [typeWalker] reaches. Owner is the named type
// whose definition holds the type, or nil at the root object. Field is
// set when the type is the type of that struct field.
type typeHit struct {
	typ   types.Type
	site  typeSite
	owner *types.TypeName
	field *types.Var
}

// typeWalker visits every type an API reaches: through aliases and their
// type arguments, named types and their exported methods, signatures with
// receivers and type parameters, exported and embedded struct fields,
// interface methods, embedded interfaces and union terms, and the
// constraints of type parameters. Visit returns false to stop the walk
// from descending into the hit. Each named type is expanded once.
type typeWalker struct {
	visit func(typeHit) bool
	seen  map[*types.TypeName]bool
}

// newTypeWalker returns a walker that calls visit for every type it reaches.
func newTypeWalker(visit func(typeHit) bool) *typeWalker {
	return &typeWalker{visit: visit, seen: map[*types.TypeName]bool{}}
}

// walk visits t, found at site inside the definition of owner.
func (w *typeWalker) walk(t types.Type, site typeSite, owner *types.TypeName) {
	w.walkField(t, site, owner, nil)
}

// walkField is walk for the type of struct field fld.
func (w *typeWalker) walkField(t types.Type, site typeSite, owner *types.TypeName, fld *types.Var) {
	if t == nil || !w.visit(typeHit{typ: t, site: site, owner: owner, field: fld}) {
		return
	}
	switch t := t.(type) {
	case *types.Alias:
		w.walkAlias(t, site)
	case *types.Named:
		w.walkNamed(t, site)
	case *types.TypeParam:
		if !w.seen[t.Obj()] {
			w.seen[t.Obj()] = true
			w.walk(t.Constraint(), siteOther, owner)
		}
	case *types.Pointer:
		w.walk(t.Elem(), site, owner)
	case *types.Slice:
		w.walk(t.Elem(), site, owner)
	case *types.Array:
		w.walk(t.Elem(), site, owner)
	case *types.Map:
		w.walk(t.Key(), site, owner)
		w.walk(t.Elem(), site, owner)
	case *types.Chan:
		w.walk(t.Elem(), site, owner)
	case *types.Signature:
		w.walkSignature(t, owner)
	case *types.Tuple:
		for v := range t.Variables() {
			w.walk(v.Type(), site, owner)
		}
	case *types.Struct:
		for fld := range t.Fields() {
			if fld.Exported() || fld.Embedded() {
				w.walkField(fld.Type(), siteField, owner, fld)
			}
		}
	case *types.Interface:
		w.walkInterface(t, site, owner)
	case *types.Union:
		for term := range t.Terms() {
			w.walk(term.Type(), site, owner)
		}
	}
}

// walkAlias expands an alias once: its type parameters and arguments, then
// the type it resolves to.
func (w *typeWalker) walkAlias(t *types.Alias, site typeSite) {
	if w.seen[t.Obj()] {
		return
	}
	w.seen[t.Obj()] = true
	w.walkTypeParams(t.TypeParams(), t.Obj())
	for arg := range t.TypeArgs().Types() {
		w.walk(arg, siteOther, t.Obj())
	}
	w.walk(types.Unalias(t), site, t.Obj())
}

// walkNamed expands a named type once: its type parameters and arguments,
// its underlying type and its exported methods.
func (w *typeWalker) walkNamed(t *types.Named, site typeSite) {
	if w.seen[t.Obj()] {
		return
	}
	w.seen[t.Obj()] = true
	w.walkTypeParams(t.Origin().TypeParams(), t.Obj())
	for arg := range t.TypeArgs().Types() {
		w.walk(arg, siteOther, t.Obj())
	}
	w.walk(t.Underlying(), site, t.Obj())
	for m := range t.Methods() {
		if m.Exported() {
			w.walk(m.Type(), siteOther, t.Obj())
		}
	}
}

// walkSignature visits a named receiver, type parameters, parameters and results
// of sig, each at its own site.
func (w *typeWalker) walkSignature(sig *types.Signature, owner *types.TypeName) {
	if recv := sig.Recv(); recv != nil && namedObj(types.Unalias(derefType(recv.Type()))) != nil {
		w.walk(recv.Type(), siteParam, owner)
	}
	w.walkTypeParams(sig.RecvTypeParams(), owner)
	w.walkTypeParams(sig.TypeParams(), owner)
	w.walk(sig.Params(), siteParam, owner)
	w.walk(sig.Results(), siteResult, owner)
}

// walkInterface visits the full method set of t and the types it embeds,
// union terms included.
func (w *typeWalker) walkInterface(t *types.Interface, site typeSite, owner *types.TypeName) {
	for m := range t.Methods() {
		w.walk(m.Type(), siteOther, owner)
	}
	for e := range t.EmbeddedTypes() {
		w.walk(e, site, owner)
	}
}

// derefType strips one pointer from t.
func derefType(t types.Type) types.Type {
	if p, ok := t.(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// walkTypeParams visits the constraint of every type parameter in list.
func (w *typeWalker) walkTypeParams(list *types.TypeParamList, owner *types.TypeName) {
	for tp := range list.TypeParams() {
		w.walk(tp, siteOther, owner)
	}
}

// namedObj returns the type name of an alias or named type, or nil.
func namedObj(t types.Type) *types.TypeName {
	switch t := t.(type) {
	case *types.Alias:
		return t.Obj()
	case *types.Named:
		return t.Obj()
	}
	return nil
}
