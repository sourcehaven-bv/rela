//go:build race

package ingest

// sanitizeTimeLimit is loose under the race detector: the release job runs
// the whole suite with -race, where "[" took 5.65 s against 0.16 s without.
// The plain run keeps the tight limit that catches a real regression.
const sanitizeTimeLimit = 60e9
