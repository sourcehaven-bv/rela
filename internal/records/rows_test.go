package records_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/records"
)

func TestRows_SeveralOwnersInRange(t *testing.T) {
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

	got, err := s.Rows(ctx, "reading", []string{"SITE-1", "SITE-2", "SITE-3", "SITE-9", "SITE-1"},
		t0.Add(-time.Hour), t0.Add(time.Hour))
	require.NoError(t, err)
	require.False(t, got.Truncated)
	var kwh []any
	for _, r := range got.Records {
		kwh = append(kwh, r.Fields["kwh"])
	}
	require.Equal(t, []any{"1", "2"}, kwh, "out of range, hidden, missing and repeated owners give no rows")

	hidden, err := s.Rows(ctx, "reading", []string{"SITE-3"}, time.Time{}, time.Time{})
	require.NoError(t, err)
	missing, err := s.Rows(ctx, "reading", []string{"SITE-9"}, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, missing, hidden, "a hidden owner reads as one without rows")
}

func TestRows_RefusesNoOrTooManyOwners(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	_, err := s.Rows(ctx, "reading", nil, time.Time{}, time.Time{})
	require.ErrorIs(t, err, records.ErrInvalid)
	_, err = s.Rows(ctx, "reading", make([]string, records.MaxRowsOwners+1), time.Time{}, time.Time{})
	require.ErrorIs(t, err, records.ErrInvalid)
}
