//go:build !race

package ingest

// sanitizeTimeLimit bounds one hostile SanitizeMarkdown call in tests.
const sanitizeTimeLimit = 1e9
