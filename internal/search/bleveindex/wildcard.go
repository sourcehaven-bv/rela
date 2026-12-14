package bleveindex

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/search"
)

const (
	// maxWildcardWords caps the words with '*' or '?' in one search. Each
	// costs as much as the index words it stands for.
	maxWildcardWords = 5
	// maxWildcardLength caps a word with a wildcard, and maxWildcardsInWord the
	// wildcards of a word with '*'. They keep the word far below the size at
	// which the index library gives up, which it does not do on an empty index.
	maxWildcardLength  = 100
	maxWildcardsInWord = 5
	// minLiteralRun is the characters in a row a word needs when it starts with
	// a wildcard, so that it does not stand for most of the index.
	minLiteralRun = 3
)

func isWildcard(word string) bool { return strings.ContainsAny(word, "*?") }

// matchesEveryWord reports whether word holds nothing but '*'.
func matchesEveryWord(word string) bool { return strings.Trim(word, "*") == "" }

// checkWildcards refuses with [search.ErrText] words whose wildcards can cost
// too much. It reads the words only, never the index: the index holds words of
// rows the caller may not read, and a refusal that depends on them would tell
// the caller which words exist.
func checkWildcards(words []string) error {
	count := 0
	for _, w := range words {
		if !isWildcard(w) || matchesEveryWord(w) {
			continue
		}
		count++
		if count > maxWildcardWords {
			return fmt.Errorf("%w: it has more than %d words with * or ?", search.ErrText, maxWildcardWords)
		}
		if err := checkWildcardWord(w); err != nil {
			return err
		}
	}
	return nil
}

// checkWildcardWord checks one word. A word of one to three '?' needs no
// characters of its own: it only stands for words of that length, and it is
// common in ordinary text.
func checkWildcardWord(w string) error {
	if utf8.RuneCountInString(w) > maxWildcardLength {
		return fmt.Errorf("%w: a word with * or ? has more than %d characters", search.ErrText, maxWildcardLength)
	}
	if strings.Contains(w, "*") && strings.Count(w, "*")+strings.Count(w, "?") > maxWildcardsInWord {
		return fmt.Errorf("%w: a word with * has more than %d wildcards", search.ErrText, maxWildcardsInWord)
	}
	if !strings.ContainsAny(w[:1], "*?") || slices.Contains([]string{"?", "??", "???"}, w) {
		return nil
	}
	runs := strings.FieldsFunc(w, func(r rune) bool { return r == '*' || r == '?' })
	longEnough := func(run string) bool { return utf8.RuneCountInString(run) >= minLiteralRun }
	if !slices.ContainsFunc(runs, longEnough) {
		return fmt.Errorf("%w: a word that starts with * or ? needs %d characters in a row", search.ErrText, minLiteralRun)
	}
	return nil
}
