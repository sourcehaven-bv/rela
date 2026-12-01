package ingest

import "github.com/Sourcehaven-BV/rela/internal/htmlmd"

// SanitizeMarkdown returns md without images, raw HTML and links whose
// scheme is not http, https or mailto. It renders md to HTML, sanitizes it
// with the htmlmd allowlist and converts it back, so a link keeps its text
// and an image or tag is dropped. Line structure survives the round trip.
//
// It fails closed: when htmlmd refuses md (too large: the limit is
// [htmlmd.MaxInput] for md and for its HTML, or no fixed point) the whole of md is escaped with [EscapeMarkdown] and reads
// as literal text.
func SanitizeMarkdown(md string) string {
	h, _, err := htmlmd.ToHTML(md)
	if err != nil {
		return EscapeMarkdown(md)
	}
	out, _, err := htmlmd.FromHTML(h)
	if err != nil {
		return EscapeMarkdown(md)
	}
	return out
}
