package ingest

import (
	"regexp"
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

// MaxSanitizeChunks is the most chunks [SanitizeMarkdown] converts in one
// body. Each conversion has a fixed cost, so thousands of one-line chunks
// cost more than one large chunk; the chunks after this many are escaped.
const MaxSanitizeChunks = 512

// MaxSanitizeCells bounds the estimated table cells in one body, summed over
// its converted chunks. A chunk with a GFM delimiter row is estimated as its
// widest line's "|" count times its line count; one without holds no table
// and counts zero. A GFM table pads every row to the header's width, so a wide
// header over many short rows costs and outputs far more than its size
// suggests. A chunk that would take the sum over the limit is escaped.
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
// [MaxSanitizeChunk], when it comes after [MaxSanitizeChunks] others or would
// take the body over [MaxSanitizeCells],
// when htmlmd refuses it, or when its output is more than twice its size.
func SanitizeMarkdown(md string) string {
	if len(md) > MaxSanitizeBody {
		return EscapeMarkdown(md)
	}
	chunks := splitBlocks(md)
	out := make([]string, 0, len(chunks))
	cells := 0
	for i, c := range chunks {
		n := tableCells(c)
		if i >= MaxSanitizeChunks || cells+n > MaxSanitizeCells {
			out = append(out, EscapeMarkdown(strings.TrimSpace(c)))
			continue
		}
		cells += n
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
	if err != nil || len(out) > 2*len(md) {
		return EscapeMarkdown(strings.TrimSpace(md))
	}
	return out
}

// delimiterRow matches a GFM table delimiter row, such as "|---|:-:|".
var delimiterRow = regexp.MustCompile(`(?m)^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)

// tableCells estimates the table cells in md: zero without a delimiter row,
// else the widest line's "|" count times the number of lines.
func tableCells(md string) int {
	if !delimiterRow.MatchString(md) {
		return 0
	}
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
