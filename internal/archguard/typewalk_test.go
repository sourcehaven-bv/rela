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
// whose definition holds the type, or nil at the root object. Field is the
// struct field whose type is, or directly contains, the type.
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
// from descending into the hit. Each named type is expanded once; the
// type arguments of each instance are visited every time.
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
	if t == nil {
		return
	}
	w.walkTypeArgs(t, owner)
	if !w.visit(typeHit{typ: t, site: site, owner: owner, field: fld}) {
		return
	}
	switch t := t.(type) {
	case *types.Alias:
		w.walkAlias(t, site, owner, fld)
	case *types.Named:
		w.walkNamed(t, site, ownerOf(t.Obj(), owner))
	case *types.TypeParam:
		if !w.seen[t.Obj()] {
			w.seen[t.Obj()] = true
			w.walk(t.Constraint(), siteOther, owner)
		}
	case *types.Pointer:
		w.walkField(t.Elem(), site, owner, fld)
	case *types.Slice:
		w.walkField(t.Elem(), site, owner, fld)
	case *types.Array:
		w.walkField(t.Elem(), site, owner, fld)
	case *types.Map:
		w.walkField(t.Key(), site, owner, fld)
		w.walkField(t.Elem(), site, owner, fld)
	case *types.Chan:
		w.walkField(t.Elem(), site, owner, fld)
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

// walkAlias expands an alias once: its type parameters and the type it
// resolves to. A predeclared alias such as any stays part of the field
// and owner that hold it, and is expanded every time.
func (w *typeWalker) walkAlias(t *types.Alias, site typeSite, outer *types.TypeName, fld *types.Var) {
	owner := ownerOf(t.Obj(), outer)
	if owner != outer {
		if w.seen[t.Obj()] {
			return
		}
		w.seen[t.Obj()] = true
		fld = nil
	}
	w.walkTypeParams(t.TypeParams(), owner)
	w.walkField(types.Unalias(t), site, owner, fld)
}

// walkNamed expands a named type once: its type parameters, underlying
// type and exported methods.
func (w *typeWalker) walkNamed(t *types.Named, site typeSite, owner *types.TypeName) {
	if w.seen[t.Obj()] {
		return
	}
	w.seen[t.Obj()] = true
	w.walkTypeParams(t.Origin().TypeParams(), owner)
	w.walk(t.Underlying(), site, owner)
	for m := range t.Methods() {
		if m.Exported() {
			w.walk(m.Type(), siteOther, owner)
		}
	}
}

// ownerOf is tn as the owner of what its definition holds, or outer for a
// predeclared type such as any or error, which belongs to no package.
func ownerOf(tn, outer *types.TypeName) *types.TypeName {
	if tn.Pkg() == nil {
		return outer
	}
	return tn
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

// walkTypeArgs visits the type arguments of an instance of a generic named
// type or alias. They belong to the site that names the instance, so they
// are visited every time, even when the walk does not expand the generic
// type itself, as for a standard library type.
func (w *typeWalker) walkTypeArgs(t types.Type, owner *types.TypeName) {
	var args *types.TypeList
	switch t := t.(type) {
	case *types.Alias:
		args = t.TypeArgs()
	case *types.Named:
		args = t.TypeArgs()
	}
	for arg := range args.Types() {
		w.walk(arg, siteOther, owner)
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
