package filter_test

import (
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestMatch_RowsRefused(t *testing.T) {
	t.Parallel()
	f, err := filter.Parse("lines=flour")
	if err != nil {
		t.Fatal(err)
	}
	pd := &metamodel.PropertyDef{Type: metamodel.PropertyTypeRows}
	_, err = filter.Match(filter.Record{}, f, pd, nil)
	if !errors.Is(err, filter.ErrRowsNotFilterable) {
		t.Fatalf("Match error = %v, want ErrRowsNotFilterable", err)
	}
}
