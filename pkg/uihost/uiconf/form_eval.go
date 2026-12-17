package uiconf

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type scalar struct{ kind, text string }

func boolean(value bool) scalar { return scalar{"boolean", strconv.FormatBool(value)} }

var decimal = regexp.MustCompile(`^[+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$`)

func number(s string) (float64, bool) {
	if !decimal.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && !math.IsInf(n, 0)
}

func (v scalar) truth() bool {
	switch v.kind {
	case "":
		return false
	case "boolean":
		return v.text == "true"
	case "number":
		n, _ := number(v.text)
		return n != 0
	default:
		return v.text != ""
	}
}

func equal(a, b scalar) bool {
	switch {
	case a.kind == "" || b.kind == "":
		return a.kind == b.kind
	case a.kind == "boolean" || b.kind == "boolean":
		return strings.EqualFold(a.text, b.text)
	case a.kind == "number" || b.kind == "number":
		x, xok := number(a.text)
		y, yok := number(b.text)
		return xok && yok && x == y
	default:
		return a.text == b.text
	}
}

func compareForm(op string, a, b scalar) bool {
	switch op {
	case "==":
		return equal(a, b)
	case "!=", "~=":
		return !equal(a, b)
	}
	if a.kind == "" || b.kind == "" {
		return false
	}
	if op == "=~" {
		if len(a.text) > maxMatch {
			return false
		}
		ok, _ := regexp.MatchString(b.text, a.text)
		return ok
	}
	c := strings.Compare(a.text, b.text)
	x, xok := number(a.text)
	y, yok := number(b.text)
	if xok && yok {
		c = cmp.Compare(x, y)
	}
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	default:
		return c >= 0
	}
}

type formDraft struct{ kinds, values map[string]string }

func (d formDraft) field(name string) (scalar, error) {
	text, ok := d.values[name]
	if !ok {
		return scalar{}, nil
	}
	switch d.kinds[name] {
	case "integer", "decimal":
		if text == "" {
			return scalar{}, nil
		}
		if _, valid := number(text); !valid {
			return scalar{}, fmt.Errorf("invalid number in %q", name)
		}
		return scalar{"number", text}, nil
	case "boolean":
		if text == "" {
			return scalar{}, nil
		}
		if text != "true" && text != "false" {
			return scalar{}, fmt.Errorf("invalid boolean in %q", name)
		}
		return boolean(text == "true"), nil
	default:
		return scalar{"string", text}, nil
	}
}

func (d formDraft) eval(e FormExpr) (scalar, error) {
	switch e.Op {
	case "field":
		return d.field(e.Text)
	case "nil":
		return scalar{}, nil
	case "true", "false":
		return boolean(e.Op == "true"), nil
	case "string", "number":
		return scalar{e.Op, e.Text}, nil
	}
	a, err := d.eval(e.Args[0])
	if err != nil {
		return scalar{}, err
	}
	switch e.Op {
	case "not":
		return boolean(!a.truth()), nil
	case "and", "or":
		if a.truth() == (e.Op == "or") {
			return a, nil
		}
		return d.eval(e.Args[1])
	}
	b, err := d.eval(e.Args[1])
	if err != nil {
		return scalar{}, err
	}
	return boolean(compareForm(e.Op, a, b)), nil
}

// FormCondition evaluates a configured condition against a draft. Only include
// permitted properties in kinds. Missing values read as nil. An error must
// never cause a field to be cleared.
func FormCondition(ctx context.Context, expr string, kinds, values map[string]string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	e, err := ParseFormExpr(expr, kinds)
	if err != nil {
		return false, err
	}
	v, err := (formDraft{kinds, values}).eval(e)
	return v.truth(), err
}
