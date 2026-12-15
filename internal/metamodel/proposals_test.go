package metamodel_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func TestProposalLifetimes(t *testing.T) {
	day := 24 * time.Hour
	for name, tc := range map[string]struct {
		block           string
		open, submitted time.Duration
		err             string
	}{
		"defaults":       {"", 7 * day, 30 * day, ""},
		"empty block":    {"proposals: {}\n", 7 * day, 30 * day, ""},
		"both set":       {"proposals:\n  open_for: 2d\n  submitted_for: 1w\n", 2 * day, 7 * day, ""},
		"one set":        {"proposals:\n  submitted_for: 12h\n", 7 * day, 12 * time.Hour, ""},
		"at the cap":     {"proposals:\n  submitted_for: 366d\n", 7 * day, 366 * day, ""},
		"over the cap":   {"proposals:\n  open_for: 367d\n", 0, 0, "proposals.open_for"},
		"not a duration": {"proposals:\n  submitted_for: soon\n", 0, 0, "proposals.submitted_for"},
		"negative":       {"proposals:\n  open_for: -1h\n", 0, 0, "proposals.open_for"},
	} {
		t.Run(name, func(t *testing.T) {
			m, err := metamodel.Parse([]byte("version: \"1\"\nentities:\n  note:\n    label: Note\n    id_prefix: \"N-\"\n    properties:\n      title: {type: string}\n" + tc.block))
			if tc.err != "" {
				require.Error(t, err)
				assert.True(t, strings.Contains(err.Error(), tc.err), err.Error())
				return
			}
			require.NoError(t, err)
			open, submitted := m.ProposalLifetimes()
			assert.Equal(t, tc.open, open)
			assert.Equal(t, tc.submitted, submitted)
		})
	}
}
