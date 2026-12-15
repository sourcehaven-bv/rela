//go:build !memorybackend

// The memorybackend build gives every build a new empty store, so nothing
// one build records reaches the next.

package appbuild_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/channels"
)

// A build refuses a realtime.yaml that changes the cardinality of a channel
// type the store of the backend has recorded. Both builds open the same
// backend, so on postgres the record comes from the database.
func TestRealtime_BootRefusesShapeRecordedInBackend(t *testing.T) {
	root := realtimeProject(t, map[string]string{"realtime.yaml": realtimeYAML})
	dsn := backendtest.DSN(t)
	svc, err := newOnDisk(t, dsn, root)
	require.NoError(t, err)
	require.NoError(t, appbuild.Channels(svc).RecordTypes(context.Background(), map[string]channels.TypeRecord{
		"room": {Anchor: channels.AnchorFamily, Cardinality: channels.CardinalityMany},
	}))
	require.NoError(t, svc.Close())

	_, err = newOnDisk(t, dsn, root)
	require.ErrorContains(t, err, "channel_types.room.cardinality: cannot change from many to one")
}
