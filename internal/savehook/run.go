package savehook

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// Set is the compiled `hooks:` of one flows.yaml, keyed by entity type. It
// holds no Lua state and is safe for concurrent use.
//
// Nil: accepted — a nil Set has no hooks.
type Set struct {
	meta  *metamodel.Metamodel
	hooks map[string]*hook
}

type hook struct {
	name string
	typ  string
	prog *lua.HookProgram
}

// Has reports whether entityType has a hook.
func (s *Set) Has(entityType string) bool {
	if s == nil {
		return false
	}
	_, ok := s.hooks[entityType]
	return ok
}

// Types returns the entity types that have a hook, sorted.
func (s *Set) Types() []string {
	if s == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(s.hooks))
}

// Result is what a hook changed.
type Result struct {
	// Name is the hook file under scripts/, for the audit label hook:<Name>.
	Name string
	// Patch sets the values the hook changed or added and unsets the ones
	// it assigned nil. A value the hook left alone is not in it.
	Patch entity.Patch
}

// Changed returns the property names the hook set or unset, sorted.
func (r Result) Changed() []string {
	names := slices.Collect(maps.Keys(r.Patch.Properties))
	return slices.Sorted(slices.Values(append(names, r.Patch.MetaUnset...)))
}

// BeforeSave runs the hook of entityType on props, the proposed values, and
// old, the stored ones (nil on create). Values enter as their stored string
// forms; rows, files and external refs are left out. A refusal, or a value
// over the input cap, is a [*metamodel.ValidationError] of type
// [metamodel.ValidationErrorHook]. Any other error is a runtime error or the
// deadline, whose text is for the server log only. A type without a hook
// returns a zero Result.
func (s *Set) BeforeSave(ctx context.Context, entityType string, props, old map[string]any) (Result, error) {
	if !s.Has(entityType) {
		return Result{}, nil
	}
	h := s.hooks[entityType]
	def, _ := s.meta.GetEntityDef(entityType)
	in := stringForms(def, props)
	var oldIn map[string]any
	if old != nil {
		oldIn = stringForms(def, old)
	}
	out, err := h.prog.Run(ctx, in, oldIn)
	if err != nil {
		return Result{}, h.classify(err)
	}
	patch, err := diff(def, in, out)
	if err != nil {
		return Result{}, fmt.Errorf("hook %s: %w", h.name, err)
	}
	return Result{Name: h.name, Patch: patch}, nil
}

func (h *hook) classify(err error) error {
	var refusal *lua.HookRefusalError
	if errors.As(err, &refusal) {
		return &metamodel.ValidationError{Type: metamodel.ValidationErrorHook, Message: refusal.Message}
	}
	if errors.Is(err, lua.ErrHookInputTooLarge) {
		return &metamodel.ValidationError{
			Type:    metamodel.ValidationErrorHook,
			Message: fmt.Sprintf("a value is over the %d KiB a before-save hook accepts", lua.MaxHookString>>10),
		}
	}
	return fmt.Errorf("hook %s: %w", h.name, err)
}

// passedIn reports whether a property of def enters a hook.
func passedIn(def *metamodel.EntityDef, name string) bool {
	if def == nil {
		return true
	}
	p, ok := def.PropertyDefs()[name]
	if !ok {
		return true
	}
	switch p.Type {
	case metamodel.PropertyTypeFile, metamodel.PropertyTypeExternalRef, metamodel.PropertyTypeRows:
		return false
	default:
		return true
	}
}

// stringForms returns the values of props that enter a hook, each as its
// stored string form, a list as []string.
func stringForms(def *metamodel.EntityDef, props map[string]any) map[string]any {
	out := make(map[string]any, len(props))
	for k, v := range props {
		if !passedIn(def, k) {
			continue
		}
		if f, ok := stringForm(v); ok {
			out[k] = f
		}
	}
	return out
}

func stringForm(v any) (any, bool) {
	switch val := v.(type) {
	case []any:
		list := make([]string, 0, len(val))
		for _, item := range val {
			s, ok := scalarForm(item)
			if !ok {
				return nil, false
			}
			list = append(list, s)
		}
		return list, true
	case []string:
		return slices.Clone(val), true
	default:
		return scalarForm(v)
	}
}

func scalarForm(v any) (string, bool) {
	switch val := v.(type) {
	case nil:
		return "", false
	case string:
		return val, true
	case bool:
		return strconv.FormatBool(val), true
	case int:
		return strconv.Itoa(val), true
	case int64:
		return strconv.FormatInt(val, 10), true
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64), true
	case time.Time:
		return val.Format(time.RFC3339), true
	case fmt.Stringer:
		return val.String(), true
	default:
		return "", false
	}
}

// diff turns the hook's output into a patch against its input: a changed
// or new value is a set, a value the hook removed is an unset, and a value
// it left alone is not in the patch.
func diff(def *metamodel.EntityDef, in, out map[string]any) (entity.Patch, error) {
	p := entity.Patch{Properties: map[string]any{}}
	for _, k := range slices.Sorted(maps.Keys(out)) {
		v := out[k]
		if !passedIn(def, k) {
			return entity.Patch{}, fmt.Errorf("set %s, a property a hook may not write", k)
		}
		if before, had := in[k]; had && sameForm(before, v) {
			continue
		}
		p.Properties[k] = typed(def, k, v)
	}
	for _, k := range slices.Sorted(maps.Keys(in)) {
		if _, kept := out[k]; !kept {
			p.MetaUnset = append(p.MetaUnset, k)
		}
	}
	return p, nil
}

func sameForm(a, b any) bool {
	as, aList := a.([]string)
	bs, bList := b.([]string)
	if aList || bList {
		return aList && bList && slices.Equal(as, bs)
	}
	return a == b
}

// typed converts a hook's string value to the Go value the property's
// type stores. A string that does not parse is kept, so structural
// validation reports it.
func typed(def *metamodel.EntityDef, name string, v any) any {
	var p metamodel.PropertyDef
	if def != nil {
		p = def.PropertyDefs()[name]
	}
	list, isList := v.([]string)
	if p.List || isList {
		if !isList {
			str, _ := v.(string)
			list = []string{str}
		}
		out := make([]any, len(list))
		for i, s := range list {
			out[i] = typedScalar(p.Type, s)
		}
		return out
	}
	str, _ := v.(string)
	return typedScalar(p.Type, str)
}

func typedScalar(typ, s string) any {
	switch typ {
	case metamodel.PropertyTypeInteger:
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
	case metamodel.PropertyTypeBoolean:
		if b, err := strconv.ParseBool(s); err == nil {
			return b
		}
	default:
	}
	return s
}
