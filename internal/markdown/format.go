package markdown

import "github.com/Sourcehaven-BV/rela/pkg/mdformat"

// DefaultLineWidth is the default line width for paragraph wrapping.
const DefaultLineWidth = mdformat.DefaultLineWidth

// FormatMarkdown is [mdformat.FormatMarkdown].
func FormatMarkdown(content string) string { return mdformat.FormatMarkdown(content) }

// FormatMarkdownWithWidth is [mdformat.FormatMarkdownWithWidth].
func FormatMarkdownWithWidth(content string, lineWidth int) string {
	return mdformat.FormatMarkdownWithWidth(content, lineWidth)
}
