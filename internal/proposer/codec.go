package proposer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// encodeOp returns the stored form of a planned op.
func encodeOp(p entitymanager.PlannedOp) (proposals.Op, error) {
	op := p.Op
	if len(op.Rows) > 0 || op.Prefix != "" || op.Variant != "" {
		return proposals.Op{}, errors.New("proposer: the planned op has a field that a proposal cannot store")
	}
	values, err := encodeValues(op, p.Base)
	if err != nil {
		return proposals.Op{}, err
	}
	out := proposals.Op{
		Kind: proposals.OpKind(op.Kind), BaseVersion: p.BaseVersion, Generated: op.Generated, AddsFace: op.AddsFace,
		Origin: op.Origin, Warnings: storedWarnings(p.Warnings),
	}
	if op.Content != nil {
		out.Body = &proposals.Text{Proposed: *op.Content}
		if p.BaseContent != nil {
			out.Body.Base = *p.BaseContent
		}
	}
	if op.Kind == entitymanager.ChangeRelate || op.Kind == entitymanager.ChangeUnrelate {
		out.Relation = &proposals.Relation{
			Type: op.Relation.Type, To: op.Relation.To, Values: values,
			From:       entity.Ref{ID: op.Relation.From, Face: op.Relation.FromFace},
			FromOrigin: op.Origin, ToOrigin: op.ToOrigin,
		}
		out.Origin = 0
		return out, nil
	}
	out.Target, out.Type, out.Values = op.Ref, op.Type, values
	return out, nil
}

func encodeValues(op entitymanager.ChangeOp, base map[string]any) ([]proposals.Value, error) {
	var out []proposals.Value
	add := func(name string, v proposals.Value) error {
		v.Property = name
		if before, ok := base[name]; ok {
			raw, err := encodeJSON(before)
			if err != nil {
				return err
			}
			v.Base = raw
		}
		out = append(out, v)
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(op.Values)) {
		raw, err := encodeJSON(op.Values[name])
		if err != nil {
			return nil, err
		}
		if err := add(name, proposals.Value{Proposed: raw}); err != nil {
			return nil, err
		}
	}
	for _, name := range slices.Compact(slices.Sorted(slices.Values(op.Unset))) {
		if err := add(name, proposals.Value{Unset: true}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func encodeJSON(v any) (json.RawMessage, error) {
	raw, err := proposals.Encode(v)
	if err != nil {
		return nil, errors.New("proposer: a value has no JSON form")
	}
	if !validText(reflect.ValueOf(v)) {
		return nil, errors.New("proposer: a value is not valid UTF-8")
	}
	return raw, nil
}

// validText reports whether every string in v is valid UTF-8. The JSON encoder
// replaces what is not, without an error. v has a JSON form, so it has no cycle.
func validText(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return utf8.ValidString(v.String())
	case reflect.Interface, reflect.Pointer:
		return v.IsNil() || validText(v.Elem())
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if !validText(it.Key()) || !validText(it.Value()) {
				return false
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if !validText(v.Index(i)) {
				return false
			}
		}
	case reflect.Struct:
		for _, field := range v.Fields() {
			if !validText(field) {
				return false
			}
		}
	default:
	}
	return true
}

// decodeOp returns the planned form of a stored op, as a later op needs it.
func decodeOp(op proposals.Op) (entitymanager.ChangeOp, error) {
	out := entitymanager.ChangeOp{
		Seq: op.Seq, Kind: entitymanager.ChangeKind(op.Kind), Type: op.Type, Ref: op.Target, Generated: op.Generated,
		AddsFace: op.AddsFace, Origin: op.Origin,
	}
	values := op.Values
	if op.Relation != nil {
		out.Relation = entity.RelationKey{
			From: op.Relation.From.ID, FromFace: op.Relation.From.Face, Type: op.Relation.Type, To: op.Relation.To,
		}
		out.Origin, out.ToOrigin = op.Relation.FromOrigin, op.Relation.ToOrigin
		values = op.Relation.Values
	}
	for _, v := range values {
		if v.Unset {
			out.Unset = append(out.Unset, v.Property)
			continue
		}
		decoded, err := decodeJSON(v.Proposed)
		if err != nil {
			return entitymanager.ChangeOp{}, fmt.Errorf("proposer: change %d holds invalid JSON", op.Seq)
		}
		if out.Values == nil {
			out.Values = map[string]any{}
		}
		out.Values[v.Property] = decoded
	}
	if op.Body != nil {
		out.Content = &op.Body.Proposed
	}
	return out, nil
}

// decodeJSON decodes a value as the entity stores do: a whole number is an
// int, whatever its size, and not a float.
func decodeJSON(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return plainNumbers(v), nil
}

func plainNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		for name, item := range t {
			t[name] = plainNumbers(item)
		}
	case []any:
		for i, item := range t {
			t[i] = plainNumbers(item)
		}
	}
	return v
}

// moreWarnings is the code of the last stored warning when an op had more
// than [proposals.MaxWarnings].
const moreWarnings = "more_warnings"

// storedWarnings returns the warnings as the store takes them: code, path and
// detail cleaned and cut, and at most [proposals.MaxWarnings]. The receipt has
// the full ones.
func storedWarnings(ws []entity.Warning) []proposals.Warning {
	if len(ws) == 0 {
		return nil
	}
	out := make([]proposals.Warning, 0, min(len(ws), proposals.MaxWarnings))
	for i, w := range ws {
		if i == proposals.MaxWarnings-1 && len(ws) > proposals.MaxWarnings {
			out = append(out, proposals.Warning{
				Code: moreWarnings, Detail: fmt.Sprintf("and %d more warnings", len(ws)-i),
			})
			break
		}
		code := cleanText(w.Code, proposals.MaxLabelRunes)
		if code == "" {
			code = "warning"
		}
		out = append(out, proposals.Warning{
			Code: code, Path: storedPath(w.Path), Detail: cleanText(w.Detail, proposals.MaxNoteRunes),
		})
	}
	return out
}

// storedPath is the path of a warning as stored, or empty when the path is too
// long to keep whole: a cut path would point at another place.
func storedPath(path string) string {
	clean := cleanText(path, proposals.MaxLabelRunes+1)
	if utf8.RuneCountInString(clean) > proposals.MaxLabelRunes {
		return ""
	}
	return clean
}

// cleanText makes s pass [proposals.CheckText] with limit: control characters
// become a space, bidi controls go, and a text that is too long is cut.
func cleanText(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r):
			return ' '
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit-1]) + "…"
}
