// Lua binding for removing a file from a file property (TKT-M15XZBL).
//
//	rela.detach_file{
//	  entity   = "DOC-1@draft",  -- the face that holds the file
//	  property = "signed",       -- a `file` property of that entity
//	  filename = "signed.pdf",   -- optional when the property holds one file
//	} -> removed_name | nil, err
//
// The write runs as the script's principal, through the same gates as the
// HTTP delete. removed_name is "" when the face held no file of that name.
// Refusals and failures return nil and a message; only a misuse of the
// arguments raises.
//
// A free function rather than a Runtime method: Runtime is at its plimsoll
// method cap.
package lua

import (
	"context"
	"errors"

	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// DetachFileRequest is the parsed argument of rela.detach_file. Filename is
// "" when the script names no file.
type DetachFileRequest struct {
	Entity   string
	Property string
	Filename string
}

// FileDetacher removes a file for rela.detach_file. Defined here at the
// consumer; the data-entry app supplies it. It acts as the principal on ctx,
// returns the name it removed ("" when there was none), and its errors are
// written for the script author.
type FileDetacher interface {
	DetachFile(ctx context.Context, req DetachFileRequest) (string, error)
}

// ErrDetachFileUnavailable is what a runtime without the data-entry app
// answers, so a script shared between runtimes fails clearly.
var ErrDetachFileUnavailable = errors.New("detach_file is not available in this runtime")

// registerDetachFile installs rela.detach_file when the runtime has a
// detacher. A method value rather than a closure over r, for the reason
// [registerAttachRender] gives.
func registerDetachFile(r *Runtime, rela *lua.LTable) {
	if r.deps.DetachFile == nil {
		return
	}
	b := detachFileBinding{detacher: r.deps.DetachFile}
	r.L.SetField(rela, "detach_file", r.L.NewFunction(b.call))
}

// detachFileBinding is rela.detach_file over one detacher.
type detachFileBinding struct {
	detacher FileDetacher
}

// detachFileKeys maps each option to its request field.
var detachFileKeys = map[string]func(*DetachFileRequest) *string{
	"entity":   func(q *DetachFileRequest) *string { return &q.Entity },
	"property": func(q *DetachFileRequest) *string { return &q.Property },
	"filename": func(q *DetachFileRequest) *string { return &q.Filename },
}

// call runs rela.detach_file. It raises when called inside a store
// transaction: the write takes the attachment lock and runs the entity's
// update automations, which must not happen while a transaction holds the
// store's lock.
func (b detachFileBinding) call(ls *lua.LState) int {
	const binding = "rela.detach_file"
	req, bad := parseDetachFile(ls.CheckTable(1))
	if bad != "" {
		ls.RaiseError("%s: %s", binding, bad)
		return 0
	}
	ctx := scriptContext(ls)
	if store.InTx(ctx) {
		ls.RaiseError("%s: cannot run inside a store transaction; call it from an action, "+
			"a background automation, a flow step or a scheduled script", binding)
		return 0
	}
	removed, err := b.detacher.DetachFile(ctx, req)
	if err != nil {
		ls.Push(lua.LNil)
		ls.Push(lua.LString(err.Error()))
		return 2
	}
	ls.Push(lua.LString(removed))
	return 1
}

// parseDetachFile reads the option table. It checks shape only: whether the
// entity and property are acceptable is the detacher's to judge. bad is the
// misuse to raise, or "".
func parseDetachFile(opts *lua.LTable) (req DetachFileRequest, bad string) {
	opts.ForEach(func(k, v lua.LValue) {
		if bad != "" {
			return
		}
		key, ok := k.(lua.LString)
		if !ok {
			bad = "options must be a table with string keys"
			return
		}
		field, known := detachFileKeys[string(key)]
		if !known {
			bad = "unknown option " + string(key)
			return
		}
		s, ok := v.(lua.LString)
		if !ok {
			bad = string(key) + " must be a string"
			return
		}
		*field(&req) = string(s)
	})
	if bad != "" {
		return req, bad
	}
	switch {
	case req.Entity == "":
		return req, "entity is required"
	case req.Property == "":
		return req, "property is required"
	}
	return req, ""
}
