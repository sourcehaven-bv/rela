package lua

import (
	"context"
	"net/http"
	"sync"

	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// modeGuarded names the rela.* bindings that write somewhere the entity
// manager does not see: attachments, records, version tags and project files.
// They refuse in proposal mode. The entity and relation writes go to
// [WriteDeps.EntityManager], which proposes them where the wiring supports it
// and otherwise refuses. The elevated writes always reach the entity manager,
// which refuses. Both record a refusal.
// TestEveryBindingIsClassified pins that a new binding is put in a group.
var modeGuarded = []string{
	"attach_file", "detach_file", "attach_render", "append_records",
	"tag_version", "untag_version", "write_file",
}

// modeGuardedPiles names the rela.piles functions that write.
var modeGuardedPiles = []string{"add", "remove"}

// guardWriteMode wraps the bindings above so that a call made in proposal
// mode raises an error. The check runs per call, because the context is the
// caller's, not the one the runtime was built with.
//
// Nil: rec accepted; a refusal then leaves no audit record.
func guardWriteMode(ls *lua.LState, rela *lua.LTable, rec RefusalRecorder, ctxFn func() context.Context) {
	wrap := func(tbl *lua.LTable, prefix string, names []string) {
		for _, name := range names {
			fn, ok := tbl.RawGetString(name).(*lua.LFunction)
			if !ok {
				continue
			}
			guard := modeGuard{name: prefix + name, fn: fn, rec: rec, ctxFn: ctxFn}
			tbl.RawSetString(name, ls.NewFunction(guard.call))
		}
	}
	wrap(rela, "", modeGuarded)
	if piles, ok := rela.RawGetString("piles").(*lua.LTable); ok {
		wrap(piles, "piles.", modeGuardedPiles)
	}
}

// modeGuard is one wrapped binding. It registers as a method value for the
// reason given on instantGuard.
type modeGuard struct {
	name  string
	fn    *lua.LFunction
	rec   RefusalRecorder
	ctxFn func() context.Context
}

// call raises an error in proposal mode, and otherwise calls the wrapped
// binding.
func (g modeGuard) call(ls *lua.LState) int {
	ctx := g.ctxFn()
	if err := writemode.Refuse(ctx, "rela."+g.name); err != nil {
		if g.rec != nil {
			g.rec.RecordRefusedWrite(ctx, g.name)
		}
		ls.RaiseError("%s", err.Error())
		return 0
	}
	return callWrapped(ls, g.fn)
}

// callWrapped calls fn with the arguments on the stack and returns its
// results.
func callWrapped(ls *lua.LState, fn *lua.LFunction) int {
	n := ls.GetTop()
	ls.Push(fn)
	for i := 1; i <= n; i++ {
		ls.Push(ls.Get(i))
	}
	ls.Call(n, lua.MultRet)
	return ls.GetTop() - n
}

// proposingClient is the http.* client of a script in proposal mode: the
// installed policy made strict. Such a script must not reach rela itself on a
// local address, where a webhook or a header-identity server would accept the
// call as another principal and write live.
var proposingClient = sync.OnceValues(func() (*http.Client, error) {
	p, _ := CurrentHTTPPolicy()
	p.Strict = true
	return NewHTTPClient(p)
})
