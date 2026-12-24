package lua

import (
	"context"

	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/tracer"
)

// traceBindings implements rela.trace_from, rela.trace_to and rela.find_path.
//
// callerCtx is read per call: the runtime's parent context is set after the
// bindings are registered.
type traceBindings struct {
	tracer    tracer.Tracer
	callerCtx func() context.Context
}

// luaTraceFrom implements rela.trace_from(id, depth?) -> table|nil
func (b *traceBindings) luaTraceFrom(ls *lua.LState) int {
	id := ls.CheckString(1)
	if id == "" {
		ls.RaiseError("entity ID cannot be empty")
		return 0
	}
	maxDepth := ls.OptInt(2, 0)

	trace := b.tracer.TraceFrom(b.callerCtx(), id, maxDepth)
	if trace == nil {
		ls.Push(lua.LNil)
		return 1
	}
	ls.Push(traceResultToTable(ls, trace))
	return 1
}

// luaTraceTo implements rela.trace_to(id, depth?) -> table|nil
func (b *traceBindings) luaTraceTo(ls *lua.LState) int {
	id := ls.CheckString(1)
	if id == "" {
		ls.RaiseError("entity ID cannot be empty")
		return 0
	}
	maxDepth := ls.OptInt(2, 0)

	trace := b.tracer.TraceTo(b.callerCtx(), id, maxDepth)
	if trace == nil {
		ls.Push(lua.LNil)
		return 1
	}
	ls.Push(traceResultToTable(ls, trace))
	return 1
}

// luaFindPath implements rela.find_path(from, to) -> table
func (b *traceBindings) luaFindPath(ls *lua.LState) int {
	from := ls.CheckString(1)
	to := ls.CheckString(2)

	if from == "" || to == "" {
		ls.RaiseError("from and to are required")
		return 0
	}

	path := b.tracer.FindPath(b.callerCtx(), from, to)
	if path == nil {
		ls.Push(lua.LNil)
		return 1
	}

	result := ls.NewTable()
	for i, step := range path {
		stepTable := ls.NewTable()
		stepTable.RawSetString("id", lua.LString(step.ID))
		stepTable.RawSetString("type", lua.LString(step.Type))
		stepTable.RawSetString("title", lua.LString(step.Title))
		stepTable.RawSetString("relation", lua.LString(step.Relation))
		result.RawSetInt(i+1, stepTable)
	}
	ls.Push(result)
	return 1
}
