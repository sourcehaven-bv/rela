package bleveindex_test

import (
	"fmt"
	"slices"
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
// and that a search at the limit runs. The answer is the same on an empty
// index: a refusal must not tell which words the index holds.
func TestIndex_SearchLimits(t *testing.T) {
	full, empty := wordsIndex(t, 30), newTestIndex(t)
	terms := make([]string, search.MaxTerms+1)
	for i := range terms {
		terms[i] = fmt.Sprintf("unknown%dx", i)
	}
	for text, want := range map[string]int{
		"w*":                               30,
		"* **":                             30,
		"*":                                30,
		"zeb*":                             1,
		"*ebr*":                            1,
		"?ebr*":                            1,
		"z*b*a":                            1,
		"zebr?":                            1,
		"?":                                30,
		"zebr? zebra?":                     1,
		"*abc????":                         0,
		"a" + strings.Repeat("?", 99):      0,
		strings.Repeat("a", 99) + "*":      0,
		"a* b* c* d* zeb* * **":            30,
		strings.Repeat("\U0001F600", 1000): 0,
		strings.Join(terms[1:], " "):       0,
	} {
		faces, err := full.Search(text, 0, store.TrivialScope())
		require.NoError(t, err, text)
		require.Len(t, faces, want, text)
		faces, err = empty.Search(text, 0, store.TrivialScope())
		require.NoError(t, err, text)
		require.Empty(t, faces)
	}
	for _, text := range []string{
		"*eb*", "?*", "*z", "*e*b*r*", "abc*?????", "*abc?????", strings.Repeat("*a", 500),
		strings.Repeat("a", 100) + "*", "a" + strings.Repeat("?", 100), "????", "?a?b?", "a* b* c* d* e* f*", "a? b? c? d? e? f?", strings.Join(terms, " "),
	} {
		_, err := full.Search(text, 0, store.TrivialScope())
		require.ErrorIs(t, err, search.ErrText, text)
		_, err = empty.Search(text, 0, store.TrivialScope())
		require.ErrorIs(t, err, search.ErrText, text)
	}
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

// TestIndex_SearchAdmitsEveryHit pins that faces the reader may not see do not
// push out a face they may, however many match and rank higher.
func TestIndex_SearchAdmitsEveryHit(t *testing.T) {
	const hidden = 10_000
	idx := newTestIndex(t)
	rows := make([]*entity.Entity, hidden+1)
	for i := range rows {
		rows[i] = entity.New(fmt.Sprintf("E-%05d", i), "note")
		rows[i].SetString("title", "zebra")
	}
	_, err := idx.IndexBatch(rows)
	require.NoError(t, err)
	last := rows[hidden].ID
	faces, err := idx.SearchAdmitted("zebra", 0, store.TrivialScope(), func(all []search.Candidate) ([]search.Candidate, error) {
		return slices.DeleteFunc(all, func(f search.Candidate) bool { return f.ID != last }), nil
	})
	require.NoError(t, err)
	require.Len(t, faces, 1)
}
