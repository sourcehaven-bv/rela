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

// MaxSanitizeCells bounds the table cells in one chunk, estimated as its
// widest line's "|" count times its line count. A GFM table pads every row
// to the header's width, so a wide header over many short rows costs and
// outputs far more than its size suggests.
const MaxSanitizeCells = 4096

// SanitizeMarkdown returns md without images, raw HTML and links whose
// scheme is not http, https or mailto. md is split at blank lines and each
// chunk is rendered to HTML, sanitized with the htmlmd allowlist and
// converted back, so a link keeps its text and an image or tag is dropped.
// Splitting can only lose structure that spans a blank line, such as a
// reference definition, and never adds markup.
//
// It fails closed: a body over [MaxSanitizeBody] is escaped whole with
// [EscapeMarkdown]. A chunk is escaped on its own when it is over
// [MaxSanitizeChunk] or [MaxSanitizeCells], when htmlmd refuses it, or when
// its output is more than twice its size.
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
	if len(md) > MaxSanitizeChunk || tableCells(md) > MaxSanitizeCells {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	h, _, err := htmlmd.ToHTML(md)
	if err != nil {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	out, _, err := htmlmd.FromHTML(h)
	if err != nil || len(out) > 2*len(md) {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	return out
}

// tableCells estimates the table cells in md: the widest line's "|" count
// times the number of lines.
func tableCells(md string) int {
	lines, widest := 0, 0
	for line := range strings.SplitSeq(md, "\n") {
		lines++
		widest = max(widest, strings.Count(line, "|"))
	}
	return lines * widest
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
