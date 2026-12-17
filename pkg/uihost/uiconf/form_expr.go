package uiconf

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// FormExpr is the portable syntax of a form condition. Leaves have a
// literal or property name in Text. Operators have one or two arguments.
type FormExpr struct {
	Op   string     `json:"op"`
	Text string     `json:"text,omitempty"`
	Args []FormExpr `json:"args,omitempty"`
}

const (
	maxFormTokens = 500
	maxFormBytes  = 32768
	maxPattern    = 200
	maxMatch      = 10000
)

var formToken = regexp.MustCompile(`^[[:space:]]*([A-Za-z_][A-Za-z_0-9]*|[-+]?[0-9]+(?:\.[0-9]+)?(?:[eE][-+]?[0-9]+)?|'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"|==|!=|~=|=~|<=|>=|[.()<>])`)
var formName = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)

type formParser struct {
	tokens []string
	fields map[string]string
}

// ParseFormExpr parses a configured condition using the permitted property
// names and their schema types. No calls, subscripts or traversal are allowed.
func ParseFormExpr(source string, kinds map[string]string) (FormExpr, error) {
	p := formParser{fields: kinds}
	if len(source) > maxFormBytes {
		return FormExpr{}, errors.New("form condition too long")
	}
	for source = strings.TrimSpace(source); source != ""; {
		token := formToken.FindStringSubmatch(source)
		if token == nil || len(p.tokens) >= maxFormTokens {
			return FormExpr{}, errors.New("invalid or excessive form condition")
		}
		p.tokens = append(p.tokens, token[1])
		source = source[len(token[0]):]
	}
	expr, err := p.parse(1)
	if err == nil && len(p.tokens) > 0 {
		return FormExpr{}, fmt.Errorf("unexpected form token %q", p.peek())
	}
	return expr, err
}

func (p *formParser) peek() string {
	if len(p.tokens) == 0 {
		return ""
	}
	return p.tokens[0]
}

func (p *formParser) take() string {
	tok := p.peek()
	if tok != "" {
		p.tokens = p.tokens[1:]
	}
	return tok
}

var precedence = map[string]int{"or": 1, "and": 2, "==": 3, "!=": 3, "~=": 3, "<": 3, "<=": 3, ">": 3, ">=": 3, "=~": 3}

func (p *formParser) parse(minimum int) (FormExpr, error) {
	left, err := p.atom()
	if err != nil {
		return FormExpr{}, err
	}
	for precedence[p.peek()] >= minimum {
		op := p.take()
		right, err := p.parse(precedence[op] + 1)
		if err != nil {
			return FormExpr{}, err
		}
		if op == "=~" {
			if right.Op != "string" || len(right.Text) > maxPattern {
				return FormExpr{}, errors.New("expected a short regex literal")
			}
			if _, err = regexp.Compile(right.Text); err != nil {
				return FormExpr{}, err
			}
		}
		left = FormExpr{Op: op, Args: []FormExpr{left, right}}
	}
	return left, nil
}

func (p *formParser) atom() (FormExpr, error) {
	tok := p.take()
	switch tok {
	case "(":
		v, err := p.parse(1)
		if err != nil {
			return FormExpr{}, err
		}
		if p.take() != ")" {
			return FormExpr{}, errors.New("unclosed form expression")
		}
		return v, nil
	case "not":
		v, err := p.atom()
		return FormExpr{Op: tok, Args: []FormExpr{v}}, err
	case "true", "false", "nil":
		return FormExpr{Op: tok}, nil
	case "form":
		sep, name := p.take(), p.take()
		if _, ok := p.fields[name]; !ok || sep != "." || !formName.MatchString(name) || name == "__proto__" || name == "constructor" || name == "prototype" {
			return FormExpr{}, fmt.Errorf("unknown form property %q", name)
		}
		return FormExpr{Op: "field", Text: name}, nil
	}
	if len(tok) > 1 && (tok[0] == '\'' || tok[0] == '"') {
		text, err := formString(tok)
		return FormExpr{Op: "string", Text: text}, err
	}
	if _, err := strconv.ParseFloat(tok, 64); err == nil && !formName.MatchString(tok) {
		return FormExpr{Op: "number", Text: tok}, nil
	}
	return FormExpr{}, fmt.Errorf("expected form value, got %q", tok)
}

func formString(tok string) (string, error) {
	var s strings.Builder
	for rest := tok[1 : len(tok)-1]; rest != ""; {
		ch, _, tail, err := strconv.UnquoteChar(rest, tok[0])
		if err != nil {
			return "", err
		}
		s.WriteRune(ch)
		rest = tail
	}
	return s.String(), nil
}
