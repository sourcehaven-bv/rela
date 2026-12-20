package records_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/records"
	"github.com/Sourcehaven-BV/rela/internal/records/filerecords"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

func TestListOwners_SeveralOwnersInRange(t *testing.T) {
	s, o := newService(t)
	ctx := context.Background()
	_, err := s.Append(ctx, "reading", []records.Input{
		{Owner: "SITE-1", TS: t0.Add(-48 * time.Hour), Fields: map[string]any{"kwh": "9"}},
		{Owner: "SITE-1", TS: t0, Fields: map[string]any{"kwh": "1"}},
		{Owner: "SITE-2", TS: t0, Fields: map[string]any{"kwh": "2"}},
		{Owner: "SITE-3", TS: t0, Fields: map[string]any{"kwh": "3"}},
	})
	require.NoError(t, err)
	o.hidden["SITE-3"] = true

	got, err := s.ListOwners(ctx, "reading", []string{"SITE-1", "SITE-2", "SITE-3", "SITE-9", "SITE-1"},
		t0.Add(-time.Hour), t0.Add(time.Hour))
	require.NoError(t, err)
	require.False(t, got.Truncated)
	var kwh []any
	for _, r := range got.Records {
		kwh = append(kwh, r.Fields["kwh"])
	}
	require.Equal(t, []any{"1", "2"}, kwh, "out of range, hidden, missing and repeated owners give no rows")

	hidden, err := s.ListOwners(ctx, "reading", []string{"SITE-3"}, time.Time{}, time.Time{})
	require.NoError(t, err)
	missing, err := s.ListOwners(ctx, "reading", []string{"SITE-9"}, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, missing, hidden, "a hidden owner reads as one without rows")
}

func TestListOwners_RefusesNoOrTooManyOwners(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	_, err := s.ListOwners(ctx, "reading", nil, time.Time{}, time.Time{})
	require.ErrorIs(t, err, records.ErrInvalid)
	many := make([]string, records.MaxBatchOwners+1)
	for i := range many {
		many[i] = "SITE-" + strconv.Itoa(i)
	}
	_, err = s.ListOwners(ctx, "reading", many, time.Time{}, time.Time{})
	require.ErrorIs(t, err, records.ErrInvalid)
}

// countingStore counts the List calls that reach the store and keeps the
// owner sets they name.
type countingStore struct {
	records.Store
	lists  int
	owners [][]string
}

func (c *countingStore) List(ctx context.Context, q records.ListQuery) (records.Page, error) {
	c.lists++
	c.owners = append(c.owners, q.Owners)
	return c.Store.List(ctx, q)
}

// TestListOwners_OneStoreReadPerPageAndTruncates pins the cost of a batch
// read, one store read per page of [records.MaxPage] rows, the
// [records.MaxBatchRows] cap, and that a hidden owner never reaches the
// store.
func TestListOwners_OneStoreReadPerPageAndTruncates(t *testing.T) {
	meta, err := metamodel.Parse([]byte(schema))
	require.NoError(t, err)
	fs, err := filerecords.New(storage.NewMemFS(), "/records", filelock.ProcessPrivate{})
	require.NoError(t, err)
	st := &countingStore{Store: fs}
	o := &owners{types: map[string]string{"SITE-1": "site", "SITE-2": "site", "SITE-3": "site"},
		hidden: map[string]bool{"SITE-3": true}}
	s, err := records.NewService(records.Deps{Store: st, Owners: o, Meta: meta, Audit: audit.NewMemory(),
		Now: func() time.Time { return t0 }})
	require.NoError(t, err)
	ctx := context.Background()

	in := make([]records.Input, 0, records.MaxBatchRows+1)
	for i := range records.MaxBatchRows + 1 {
		owner := []string{"SITE-1", "SITE-2"}[i%2]
		in = append(in, records.Input{Owner: owner, TS: t0.Add(-time.Duration(i) * time.Second),
			Fields: map[string]any{"kwh": "1"}})
	}
	for start := 0; start < len(in); start += records.MaxPage {
		_, err = s.Append(ctx, "reading", in[start:min(start+records.MaxPage, len(in))])
		require.NoError(t, err)
	}

	st.lists, st.owners = 0, nil
	got, err := s.ListOwners(ctx, "reading", []string{"SITE-1", "SITE-2", "SITE-3"}, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.True(t, got.Truncated)
	require.Len(t, got.Records, records.MaxBatchRows)
	require.Equal(t, records.MaxBatchRows/records.MaxPage+1, st.lists)
	for _, set := range st.owners {
		require.Equal(t, []string{"SITE-1", "SITE-2"}, set, "a hidden owner never reaches the store")
	}

	st.lists = 0
	none, err := s.ListOwners(ctx, "reading", []string{"SITE-3"}, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Empty(t, none.Records)
	require.Zero(t, st.lists, "only hidden owners: no store read")
}
