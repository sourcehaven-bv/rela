package datamigration

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	lua "github.com/yuin/gopher-lua"
)

// hiddenValue stands in for a stored property value in operator-facing text.
// Migration output ends up in deploy logs, and a stored value can be
// personal data, so messages name the entity, property or relation and leave
// the value out unless the operator opts in with --show-values.
const hiddenValue = "a stored value (hidden; --show-values prints it)"

// valueText renders a stored value for a note or an error: the value itself
// only when the operator opted in.
func (x *Exec) valueText(v any) string {
	if x.ShowValues {
		return fmt.Sprintf("%q", fmt.Sprint(v))
	}
	return hiddenValue
}

var luaErrorLine = regexp.MustCompile(`^<string>:(\d+):`)

// scriptError wraps an error a `lua:` step's script raised. Its message is
// operator-written text that can quote property values, so without
// --show-values only the line it came from is kept. A syntax error carries
// only source text and is kept whole; a cancelled run reports ctx's error.
func (x *Exec) scriptError(ctx context.Context, op string, err error) error {
	var apiErr *lua.ApiError
	if x.ShowValues || !errors.As(err, &apiErr) || apiErr.Type == lua.ApiErrorSyntax {
		return fmt.Errorf("%s: %w", op, err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", op, ctxErr)
	}
	at := ""
	if m := luaErrorLine.FindStringSubmatch(lua.LVAsString(apiErr.Object)); m != nil {
		at = " at line " + m[1]
	}
	return fmt.Errorf("%s: the script raised an error%s; its message is hidden because it can "+
		"hold property values (--show-values prints it)", op, at)
}

// computedError wraps an error from evaluating an entity's computed
// properties. A host function such as date_add quotes the argument it
// rejected, which can be a stored value, so without --show-values the message
// is left out. A cancelled run reports ctx's error.
func (x *Exec) computedError(ctx context.Context, err error) error {
	if x.ShowValues {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return errors.New("computed properties could not be evaluated; the message is hidden because it can " +
		"hold property values (--show-values prints it)")
}

// gatePrint turns the script's print() into a no-op unless the operator
// passed --show-values: print writes to stdout, and a script that prints an
// entity prints its stored values.
func (x *Exec) gatePrint(ls *lua.LState) {
	if x.ShowValues {
		return
	}
	ls.SetGlobal("print", ls.NewFunction(func(*lua.LState) int { return 0 }))
}
