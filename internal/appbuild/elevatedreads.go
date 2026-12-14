package appbuild

import (
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/worlds"
)

// cascadeScriptRunner builds the automation-cascade script runner, granting
// bypass_acl closures a RAW read handle (admin.get_entity et al.) plus the
// audit sink that records its use (TKT-ACSBSA).
//
// The capability is inert until an action is allow_acl_bypass AND the
// cascade Mutator offers ElevatedProvider — the same two keys that gate
// elevated writes. The reader is the raw store, named through
// visibility.Unrestricted so this ungated path shows up in the grep that
// enumerates them (TKT-1WV50C). Since TKT-80EWGM this is the ONLY raw read
// a script runtime can reach — the always-present write-prep handle is gone.
func cascadeScriptRunner(
	engine *script.Engine, readDeps lua.ReadDeps, st store.Store, sink audit.Audit,
	w worlds.Compiled, pileWriter lua.PileWriter,
) *script.LuaScriptRunner {
	return script.NewLuaScriptRunnerWithElevatedReads(engine, readDeps, script.ReadElevation{
		Reader:   unrestrictedReader(st, w, historySchema(readDeps.Meta)),
		Recorder: NewElevationAuditor(sink),
	}).WithPiles(pileWriter)
}

// NewElevationAuditor returns the elevated-read audit recorder over sink, or
// a genuinely nil interface when no sink is wired (which the lua side reads
// as "recording disabled").
//
// Exported so appbuildtest can build the SAME elevation bundle production
// does — a fixture that granted elevated reads without the audit trace would
// let a test pass while the wiring it stands in for has the audit gap.
//
// This wrapper exists for ONE reason: the nil conversion. audit's
// constructor returns *audit.ElevationRecorder, and assigning a nil one
// straight into lua's interface-typed ElevationRecorder field yields a TYPED
// nil, which is != nil — lua's `ElevationRecorder == nil` guard would pass
// and the first elevated read would nil-deref, killing the process on a path
// that is supposed to degrade quietly. Returning the INTERFACE type here
// makes the nil a real nil. Same trap as RR-5QQL1Z.
func NewElevationAuditor(sink audit.Audit) lua.ElevationRecorder {
	if sink == nil {
		return nil
	}
	return audit.NewElevationRecorder(sink)
}

// NewRefusalAuditor returns the recorder of script writes refused in proposal
// mode. It returns the interface type for the reason given on
// [NewElevationAuditor].
//
// Nil: a nil sink returns nil, which records nothing.
func NewRefusalAuditor(sink audit.Audit) lua.RefusalRecorder {
	if sink == nil {
		return nil
	}
	return audit.NewRefusalRecorder(sink)
}

// familiesOption is the resolver option that lists a type's faces in
// declaration order, from the compiled families scope (TKT-7IZHP0 design
// §3.1, G18). Every resolver appbuild wires takes it, so a Family reads the
// same on every read tier.
func familiesOption(w worlds.Compiled) visibility.ResolverOption {
	families := w.Families()
	return visibility.WithFamilies(func() store.WorldScope { return families })
}

// unrestrictedReader is [visibility.Unrestricted] over st, listing faces by
// w's families, resolving bare ids in w's default world, and serving st's
// version history when its backend keeps one.
func unrestrictedReader(
	st store.Store, w worlds.Compiled, schema visibility.EntitySchema,
) *visibility.UnrestrictedReader {
	return visibility.Unrestricted(st, familiesOption(w)).
		WithWorld(visibility.WorldOf(w.DefaultWorld())).
		WithHistory(versionServiceFor(st), versionTagReaderFor(st), schema)
}

// historySchema is meta as the schema a script reader serves history under,
// or nil without one: a nil *Metamodel in the interface would not read as
// absent.
func historySchema(meta *metamodel.Metamodel) visibility.EntitySchema {
	if meta == nil {
		return nil
	}
	return meta
}
