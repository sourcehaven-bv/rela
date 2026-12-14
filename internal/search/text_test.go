package search_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/search"
)

// manyTerms is a text of n different words.
func manyTerms(n int) string {
	words := make([]string, n)
	for i := range words {
		words[i] = fmt.Sprintf("word%d", i)
	}
	return strings.Join(words, " ")
}

// TestTerms pins that a repeat is the only word left out, and that a text over
// a limit is refused rather than cut.
func TestTerms(t *testing.T) {
	got, err := search.Terms("  Alpha beta ALPHA\tbeta alpha* ")
	require.NoError(t, err)
	require.Equal(t, []string{"alpha", "beta", "alpha*"}, got)

	for name, text := range map[string]string{
		"empty":         "",
		"most terms":    manyTerms(search.MaxTerms),
		"repeats":       manyTerms(search.MaxTerms) + strings.Repeat(" word1", 5000),
		"longest word":  strings.Repeat("é", 1000),
		"replaced text": "�",
	} {
		_, err := search.Terms(text)
		require.NoError(t, err, name)
	}
	for name, text := range map[string]string{
		"one term more": manyTerms(search.MaxTerms + 1),
		"longer word":   strings.Repeat("é", 1001),
		"NUL":           "a\x00b",
		"not UTF-8":     "a \xff",
	} {
		_, err := search.Terms(text)
		require.ErrorIs(t, err, search.ErrText, name)
		require.Less(t, len(err.Error()), 100, "the message holds no text of the caller")
	}
}
