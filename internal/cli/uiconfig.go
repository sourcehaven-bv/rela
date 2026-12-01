package cli

// The CLI validates data-entry.yaml (`rela validate`, `rela analyze`), so it
// links the checks of the keys only the web UI reads. Without them
// dataentryconfig.ValidateConfig refuses those keys.
import _ "github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig" // registers the UI key checks
