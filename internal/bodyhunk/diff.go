package bodyhunk

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Diff returns the hunks that turn base into proposed. It diffs lines first
// and then words, on rune boundaries, inside each run of changed lines, so a
// small edit in a long line gives a small hunk. Diff(base, base) returns no
// hunks. Text is compared byte for byte, without Unicode normalization.
//
// It returns [ErrLineEndings] when base and proposed do not use the same line
// ending, [ErrTooLarge] past a cap, and [ErrAmbiguous] when a hunk could not
// be placed back on base itself. With a nil error, applying every hunk to
// base yields proposed.
func Diff(base, proposed string) ([]Hunk, error) {
	return NewBudget(MaxEdits).Diff(base, proposed)
}

// Budget caps the edit distance that several diffs spend together, so that a
// caller diffing many bodies does bounded work in all. Each diff also stays
// under [MaxEdits].
type Budget struct{ left int }

// NewBudget returns a Budget of edits edits.
func NewBudget(edits int) *Budget { return &Budget{left: edits} }

// Diff is [Diff] paid from b. A diff that passes the budget returns
// [ErrTooLarge] and spends what was left of its share.
func (b *Budget) Diff(base, proposed string) ([]Hunk, error) {
	if !sameLineEndings(base, proposed) {
		return nil, ErrLineEndings
	}
	if base == proposed {
		return nil, nil
	}
	limit := min(MaxEdits, b.left)
	regions, spent, err := diffRegions(base, proposed, limit)
	b.left -= spent
	if err != nil {
		return nil, err
	}
	return hunksFor(base, regions)
}

type lineEnding int

const (
	endingNone lineEnding = iota
	endingLF
	endingCRLF
	endingMixed
)

func endingOf(s string) lineEnding {
	lf, crlf := strings.Count(s, "\n"), strings.Count(s, "\r\n")
	switch {
	case lf == 0:
		return endingNone
	case crlf == 0:
		return endingLF
	case crlf == lf:
		return endingCRLF
	default:
		return endingMixed
	}
}

// SameLineEndings reports whether a and b can be split into hunks together:
// neither mixes LF and CRLF, and they use the same one when both have line
// breaks. [Diff] checks base against proposed; a caller checks the live text
// against both.
func SameLineEndings(a, b string) bool { return sameLineEndings(a, b) }

func sameLineEndings(a, b string) bool {
	ea, eb := endingOf(a), endingOf(b)
	if ea == endingMixed || eb == endingMixed {
		return false
	}
	return ea == endingNone || eb == endingNone || ea == eb
}

// region is a replaced byte span of base and its replacement.
type region struct {
	start, end int
	repl       string
}

// diffRegions diffs within limit edits and returns how many it spent: all of
// limit when it passes a cap.
func diffRegions(base, proposed string, limit int) ([]region, int, error) {
	if strings.Count(base, "\n") > MaxLines || strings.Count(proposed, "\n") > MaxLines {
		return nil, 0, ErrTooLarge
	}
	a, b := splitLines(base), splitLines(proposed)
	if len(a) > MaxLines || len(b) > MaxLines {
		return nil, 0, ErrTooLarge
	}
	groups, d, ok := diffTokens(a, b, limit)
	if !ok {
		return nil, limit, ErrTooLarge
	}
	r := refiner{
		base: base, proposed: proposed,
		aOff: offsets(a), bOff: offsets(b),
		budget: limit - d,
	}
	for _, g := range groups {
		if err := r.add(g); err != nil {
			return nil, limit, err
		}
	}
	return r.regions, limit - r.budget, nil
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func offsets(tokens []string) []int {
	off := make([]int, len(tokens)+1)
	for i, t := range tokens {
		off[i+1] = off[i] + len(t)
	}
	return off
}

// refiner turns changed line runs into regions, refining a run that both
// deletes and inserts lines with a word diff paid from the shared budget.
type refiner struct {
	base, proposed string
	aOff, bOff     []int
	budget         int
	regions        []region
}

func (r *refiner) add(g group) error {
	oldStart, oldEnd := r.aOff[g.aStart], r.aOff[g.aEnd]
	newStart, newEnd := r.bOff[g.bStart], r.bOff[g.bEnd]
	if g.aStart == g.aEnd || g.bStart == g.bEnd {
		return r.push(region{start: oldStart, end: oldEnd, repl: r.proposed[newStart:newEnd]})
	}
	ta, tb := tokenize(r.base[oldStart:oldEnd]), tokenize(r.proposed[newStart:newEnd])
	words, d, ok := diffTokens(ta, tb, r.budget)
	if !ok {
		return ErrTooLarge
	}
	r.budget -= d
	ao, bo := offsets(ta), offsets(tb)
	for _, w := range mergeBlankGaps(words, ta) {
		repl := r.proposed[newStart+bo[w.bStart] : newStart+bo[w.bEnd]]
		if err := r.push(region{start: oldStart + ao[w.aStart], end: oldStart + ao[w.aEnd], repl: repl}); err != nil {
			return err
		}
	}
	return nil
}

func (r *refiner) push(reg region) error {
	if len(r.regions) == MaxHunks {
		return ErrTooLarge
	}
	r.regions = append(r.regions, reg)
	return nil
}

type tokenClass int

const (
	classOther tokenClass = iota
	classWord
	classBlank
)

func classOf(r rune) tokenClass {
	switch {
	case r == '\n':
		return classOther
	case unicode.IsSpace(r):
		return classBlank
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return classWord
	default:
		return classOther
	}
}

// tokenize splits s on rune boundaries into runs of word runes, runs of
// blanks other than a newline, and single other runes. A byte that is not
// valid UTF-8 is a token of its own.
func tokenize(s string) []string {
	var tokens []string
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		c, j := classOf(r), i+size
		for c != classOther && j < len(s) {
			next, n := utf8.DecodeRuneInString(s[j:])
			if classOf(next) != c {
				break
			}
			j += n
		}
		tokens = append(tokens, s[i:j])
		i = j
	}
	return tokens
}

// mergeBlankGaps joins word groups separated only by blanks on one line, so
// "a b" to "c d" is one hunk and not two.
func mergeBlankGaps(groups []group, a []string) []group {
	var merged []group
	for _, g := range groups {
		if n := len(merged); n > 0 && isBlankGap(a[merged[n-1].aEnd:g.aStart]) {
			merged[n-1].aEnd, merged[n-1].bEnd = g.aEnd, g.bEnd
			continue
		}
		merged = append(merged, g)
	}
	return merged
}

func isBlankGap(tokens []string) bool {
	for _, t := range tokens {
		r, _ := utf8.DecodeRuneInString(t)
		if classOf(r) != classBlank {
			return false
		}
	}
	return true
}

func hunksFor(base string, regions []region) ([]Hunk, error) {
	hunks := make([]Hunk, 0, len(regions))
	for _, reg := range regions {
		h := Hunk{
			Old:    base[reg.start:reg.end],
			New:    reg.repl,
			Prefix: base[contextStart(base, reg.start):reg.start],
			Suffix: base[reg.end:contextEnd(base, reg.end)],
		}
		if _, ok := locate(base, h); !ok {
			return nil, ErrAmbiguous
		}
		hunks = append(hunks, h)
	}
	return hunks, nil
}

func lineStart(s string, p int) int {
	return strings.LastIndexByte(s[:p], '\n') + 1
}

func lineEnd(s string, p int) int {
	if i := strings.IndexByte(s[p:], '\n'); i >= 0 {
		return p + i + 1
	}
	return len(s)
}

// contextStart returns where a hunk's prefix starts: the start of the line
// before the one that holds p.
func contextStart(s string, p int) int {
	ls := lineStart(s, p)
	if ls == 0 {
		return 0
	}
	return lineStart(s, ls-1)
}

// contextEnd returns where a hunk's suffix ends: the end of the line after
// the one that holds p, or the end of p's line when p starts a line.
func contextEnd(s string, p int) int {
	le := lineEnd(s, p)
	if p == 0 || s[p-1] == '\n' {
		return le
	}
	return lineEnd(s, le)
}
