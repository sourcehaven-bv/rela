package archguard

// txCtxAllowlist pins the Tx callbacks that do not mark their ctx with
// store.ContextInTx (see unmarkedTxCallbacks). It may only shrink.
var txCtxAllowlist = map[string]allowed{
	"internal/perfseed/load.go": {1, "the write callback captures the caller's ctx and cannot take " +
		"the marked one; perf seeding writes rows only and never tags a version"},
}
