//go:build race

package ingest

// sanitizeTimeLimit is looser under the race detector, which slows the
// conversion several times.
const sanitizeTimeLimit = 10e9
