package writemode_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

func TestWith_OnlyTightens(t *testing.T) {
	ctx := context.Background()
	assert.Equal(t, writemode.Live, writemode.From(ctx))
	assert.Equal(t, writemode.Live, writemode.From(writemode.With(ctx, writemode.Live)))

	proposing := writemode.With(ctx, writemode.Propose)
	assert.Equal(t, writemode.Propose, writemode.From(proposing))
	assert.Equal(t, writemode.Propose, writemode.From(writemode.With(proposing, writemode.Live)),
		"Live must not undo Propose")
	assert.Equal(t, writemode.Propose, writemode.From(context.WithoutCancel(proposing)))
	assert.Equal(t, writemode.Propose, writemode.From(writemode.With(ctx, writemode.Mode(7))),
		"an unknown mode fails closed")
}

func TestParse(t *testing.T) {
	tests := []struct {
		in      string
		want    writemode.Mode
		wantErr bool
	}{
		{"", writemode.Live, false},
		{"live", writemode.Live, false},
		{"propose", writemode.Propose, false},
		{"Propose", writemode.Propose, true},
		{"proposal", writemode.Propose, true},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := writemode.Parse(tc.in)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantErr, err != nil)
		})
	}
}

func TestStricter(t *testing.T) {
	assert.Equal(t, writemode.Live, writemode.Live.Stricter(writemode.Live))
	assert.Equal(t, writemode.Propose, writemode.Live.Stricter(writemode.Propose))
	assert.Equal(t, writemode.Propose, writemode.Propose.Stricter(writemode.Live))
	assert.Equal(t, writemode.Propose, writemode.Mode(7).Stricter(writemode.Live))
}

func TestRefuse(t *testing.T) {
	require.NoError(t, writemode.Refuse(context.Background(), "create_entity"))

	err := writemode.Refuse(writemode.With(context.Background(), writemode.Propose), "create_entity")
	var refused *writemode.RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, "create_entity", refused.Operation)
	assert.Contains(t, err.Error(), "proposal mode")
}
