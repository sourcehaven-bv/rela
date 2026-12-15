package search

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxTerms caps the different words of one search text. An index that
	// matches each word on its own does work for each of them.
	MaxTerms = 50
	// maxTermLength caps the characters of one word. An index builds an
	// automaton as large as the word.
	maxTermLength = 1000
)

// ErrText marks a search text that no search runs. The message says why and
// holds no text of the caller, so it may be shown.
var ErrText = errors.New("invalid search text")

// Terms returns the different words of text in lower case, in order of first
// use. It refuses with [ErrText] a text with more than [MaxTerms] of them, with
// a word that is too long, or that is not valid text: PostgreSQL holds no such
// text. Nothing is left out but a repeat, because a search with fewer words has
// another result.
//
// [ValidateQuery] calls it for every backend, also for one that matches the
// text as a whole, so a search is refused or runs the same way on each.
func Terms(text string) ([]string, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, fmt.Errorf("%w: it is not valid UTF-8 text", ErrText)
	}
	var terms []string
	seen := map[string]bool{}
	for word := range strings.FieldsSeq(strings.ToLower(text)) {
		if seen[word] {
			continue
		}
		if len(terms) == MaxTerms {
			return nil, fmt.Errorf("%w: it has more than %d different words", ErrText, MaxTerms)
		}
		if utf8.RuneCountInString(word) > maxTermLength {
			return nil, fmt.Errorf("%w: a word has more than %d characters", ErrText, maxTermLength)
		}
		seen[word] = true
		terms = append(terms, word)
	}
	return terms, nil
}
