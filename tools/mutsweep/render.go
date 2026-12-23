package mutsweep

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// maxListed caps the findings in an issue; GitHub refuses a body of more than
// 65536 characters. maxSource caps the source text of one row.
const (
	maxListed = 100
	maxSource = 160
)

// Summary is one line for a log or a step summary.
func (r Report) Summary() string {
	parts := make([]string, 0, len(r.Counts))
	for _, status := range slices.Sorted(maps.Keys(r.Counts)) {
		parts = append(parts, fmt.Sprintf("%s %d", strings.ToLower(status), r.Counts[status]))
	}
	line := fmt.Sprintf("%s: %s, %d new, %d removable from the baseline (%s)",
		r.Package, r.Outcome, len(r.New), len(r.Removable), strings.Join(parts, ", "))
	if r.Reason != "" {
		line += ": " + r.Reason
	}
	return line
}

// Markdown is the issue text for a report with findings. Its first line holds a
// hash of the set of findings, which scripts/mutation-issues.sh compares to see
// whether the set changed.
func (r Report) Markdown() string {
	var b strings.Builder
	keys := make([]string, 0, len(r.New))
	for _, m := range r.New {
		keys = append(keys, m.Key)
	}
	slices.Sort(keys)
	fmt.Fprintf(&b, "<!-- findings:%x -->\n", sha256.Sum256([]byte(strings.Join(keys, "\n"))))
	fmt.Fprintf(&b, "The mutation sweep changed one operator at a time in `%s`. "+
		"The tests of the package did not catch these **%d** changes, and they are not in the baseline.\n\n", r.Package, len(r.New))
	b.WriteString("| Where | Change | Result | Source |\n|---|---|---|---|\n")
	for _, m := range r.New[:min(len(r.New), maxListed)] {
		op := m.ID[strings.LastIndex(m.ID, ":")+1:]
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
			codeCell(fmt.Sprintf("%s:%d", m.File, m.Line)), codeCell(op), codeCell(m.Status), codeCell(m.Source))
	}
	if more := len(r.New) - maxListed; more > 0 {
		fmt.Fprintf(&b, "\n%d more are in the report attached to the run.\n", more)
	}
	fmt.Fprintf(&b, `
What to do with each row:

- **The change matters:** add a test that fails with it.
- **The change makes no difference**, or a test in another package guards it:
  accept it with %[1]sjust mutation-sweep-update %[2]s%[1]s. That accepts every
  current finding of the package, so check the added lines in the diff.
- **The result is not LIVED or NOT COVERED:** the tests gave no verdict, for
  example because they timed out. Run the sweep again before you act on it.
- **The code itself is wrong** and that weakens security: do not discuss it here.
  Contact the maintainers privately, as "Reporting vulnerabilities" in
  %[1]sdocs/server-security.md%[1]s describes.

Reproduce with %[1]sjust mutation-sweep %[2]s%[1]s. A later sweep updates this issue,
and closes it when nothing is left.
`, "`", r.Package)
	return b.String()
}

// codeCell renders source as inline code in a table cell. A backtick would end
// the code span, a pipe the cell and a carriage return the row.
func codeCell(source string) string {
	if runes := []rune(source); len(runes) > maxSource {
		source = string(runes[:maxSource]) + "..."
	}
	source = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), r == '\u2028', r == '\u2029':
			return ' '
		case r == '`':
			return '\''
		}
		return r
	}, source)
	return "`" + strings.ReplaceAll(source, "|", `\|`) + "`"
}
