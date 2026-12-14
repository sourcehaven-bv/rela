package bleveindex

import (
	"fmt"
	"strings"

	index "github.com/blevesearch/bleve_index_api"

	"github.com/Sourcehaven-BV/rela/internal/search"
)

const (
	// maxWildcards caps the '*' and '?' of one search. The automaton of a
	// word grows much faster than their number.
	maxWildcards = 20
	// maxWildcardWords caps the index words that the wildcard words of one
	// search stand for, together. Each costs as much as a word of its own.
	maxWildcardWords = 1000
)

func isWildcard(word string) bool { return strings.ContainsAny(word, "*?") }

// matchesEveryWord reports whether word holds nothing but '*'.
func matchesEveryWord(word string) bool { return strings.Trim(word, "*") == "" }

// checkWildcards refuses with [search.ErrText] words whose wildcards cost more
// than the limits above. It counts in the "all" field, which holds the text of
// every other field the search reads.
func (idx *Index) checkWildcards(words []string) error {
	var wild []string
	count := 0
	for _, w := range words {
		if isWildcard(w) && !matchesEveryWord(w) {
			wild = append(wild, w)
			count += strings.Count(w, "*") + strings.Count(w, "?")
		}
	}
	if len(wild) == 0 {
		return nil
	}
	if count > maxWildcards {
		return fmt.Errorf("%w: it has more than %d wildcards", search.ErrText, maxWildcards)
	}
	adv, err := idx.index.Advanced()
	if err != nil {
		return fmt.Errorf("bleveindex: open index: %w", err)
	}
	reader, err := adv.Reader()
	if err != nil {
		return fmt.Errorf("bleveindex: read index: %w", err)
	}
	defer reader.Close()
	dict, ok := reader.(index.IndexReaderRegexp)
	if !ok {
		return fmt.Errorf("bleveindex: %T cannot count the words of a wildcard", reader)
	}
	left := maxWildcardWords
	for _, w := range wild {
		n, err := countWords(dict, w, left)
		if err != nil {
			return err
		}
		if left -= n; left < 0 {
			return fmt.Errorf("%w: its wildcards match more than %d words; use more letters",
				search.ErrText, maxWildcardWords)
		}
	}
	return nil
}

// countWords counts the index words that wildcard word stands for, and stops
// when it has more than limit.
func countWords(dict index.IndexReaderRegexp, word string, limit int) (n int, err error) {
	terms, err := dict.FieldDictRegexp("all", wildcardReplacer.Replace(word))
	if err != nil {
		return 0, fmt.Errorf("bleveindex: words of a wildcard: %w", err)
	}
	defer terms.Close()
	for n <= limit {
		entry, err := terms.Next()
		if err != nil {
			return 0, fmt.Errorf("bleveindex: words of a wildcard: %w", err)
		}
		if entry == nil {
			break
		}
		n++
	}
	return n, nil
}
