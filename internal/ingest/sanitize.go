package ingest

import (
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/htmlmd"
)

// MaxSanitizeChunk is the largest chunk, in bytes, that [SanitizeMarkdown]
// converts. goldmark's link parsing is quadratic in a run of "[", so the
// cost of one chunk is bounded by its size; a larger chunk is escaped.
const MaxSanitizeChunk = 4 << 10

// MaxSanitizeBody is the largest body, in bytes, that [SanitizeMarkdown]
// converts. A larger body is escaped whole, which bounds the cost of one
// call to MaxSanitizeBody/MaxSanitizeChunk chunk conversions.
const MaxSanitizeBody = 32 << 10

// SanitizeMarkdown returns md without images, raw HTML and links whose
// scheme is not http, https or mailto. md is split at blank lines and each
// chunk is rendered to HTML, sanitized with the htmlmd allowlist and
// converted back, so a link keeps its text and an image or tag is dropped.
// Splitting can only lose structure that spans a blank line, such as a
// reference definition, and never adds markup.
//
// It fails closed: a body over [MaxSanitizeBody] is escaped whole with
// [EscapeMarkdown], and a chunk over [MaxSanitizeChunk] or one htmlmd
// refuses is escaped on its own.
func SanitizeMarkdown(md string) string {
	if len(md) > MaxSanitizeBody {
		return EscapeMarkdown(md)
	}
	chunks := splitBlocks(md)
	out := make([]string, 0, len(chunks))
	for _, c := range chunks {
		if s := sanitizeChunk(c); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
}

func sanitizeChunk(md string) string {
	if len(md) > MaxSanitizeChunk {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	h, _, err := htmlmd.ToHTML(md)
	if err != nil {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	out, _, err := htmlmd.FromHTML(h)
	if err != nil {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	return out
}

// splitBlocks splits md at blank lines that lie outside a fenced code
// block, so a fence with blank lines inside stays one chunk.
func splitBlocks(md string) []string {
	var chunks []string
	var cur []string
	fence := ""
	for line := range strings.SplitSeq(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case fence != "" && strings.HasPrefix(trimmed, fence):
			fence = ""
		case fence == "" && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
			fence = trimmed[:3]
		case fence == "" && strings.TrimSpace(line) == "":
			if len(cur) > 0 {
				chunks = append(chunks, strings.Join(cur, "\n"))
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		chunks = append(chunks, strings.Join(cur, "\n"))
	}
	return chunks
}
