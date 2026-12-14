package bleveindex_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/search/bleveindex"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// wordsIndex holds n entities, each with a word "w<n>" of its own, and the
// word "zebra" on the first.
func wordsIndex(t *testing.T, n int) *bleveindex.Index {
	t.Helper()
	idx := newTestIndex(t)
	rows := make([]*entity.Entity, n)
	for i := range rows {
		rows[i] = entity.New(fmt.Sprintf("E-%d", i), "note")
		rows[i].SetString("title", fmt.Sprintf("w%d", i))
	}
	rows[0].SetString("title", "w0 zebra")
	_, err := idx.IndexBatch(rows)
	require.NoError(t, err)
	return idx
}

// TestIndex_SearchLimits pins that a search over a limit is refused, not cut,
// and that a search at the limit runs.
func TestIndex_SearchLimits(t *testing.T) {
	idx := wordsIndex(t, 1000)
	run := func(text string) (int, error) {
		faces, err := idx.Search(text, 0, store.TrivialScope())
		return len(faces), err
	}
	for text, want := range map[string]int{
		"w*":                          1000,
		"w* w*":                       1000,
		"*":                           1000,
		"* ** w1*":                    1000,
		"zeb*":                        1,
		"*" + strings.Repeat("?", 19): 0,
	} {
		n, err := run(text)
		require.NoError(t, err, text)
		require.Equal(t, want, n, text)
	}
	for _, text := range []string{
		"w* z*", "?*", strings.Repeat("?", 21), strings.Repeat("*a", 500), "zeb* ?a?b?c?d?e?f?g?h?i?j ?k?l?m?n?o?p?q?r?s?t",
	} {
		_, err := run(text)
		require.ErrorIs(t, err, search.ErrText, text)
	}
	terms := make([]string, search.MaxTerms+1)
	for i := range terms {
		terms[i] = fmt.Sprintf("unknown%dx", i)
	}
	_, err := run(strings.Join(terms, " "))
	require.ErrorIs(t, err, search.ErrText)
	_, err = run(strings.Join(terms[1:], " "))
	require.NoError(t, err)
}

// TestIndex_RepeatedTerm pins that a repeated word changes neither the hits
// nor their order.
func TestIndex_RepeatedTerm(t *testing.T) {
	idx := wordsIndex(t, 30)
	once, err := idx.Search("w1 zebra", 0, store.TrivialScope())
	require.NoError(t, err)
	require.NotEmpty(t, once)
	again, err := idx.Search("w1 zebra"+strings.Repeat(" ZEBRA w1", 2000), 0, store.TrivialScope())
	require.NoError(t, err)
	require.Equal(t, once, again)
}
