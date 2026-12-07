//go:build headless

package main

import (
	// The checks of Deck's ui.deck block: without them a headless server
	// accepts that block unchecked, with only a warning (TKT-YW5N8WQ).
	_ "github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
	"github.com/Sourcehaven-BV/rela/pkg/relaserver"
)

// uiOptions serves no UI: a headless build is API-only.
//
// coverage-ignore-func: main function - entry point
func uiOptions() (opts []relaserver.Option, code int) { return nil, 0 }
