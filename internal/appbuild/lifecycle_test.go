package appbuild

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCloseAssemblyConcurrentWithClose(t *testing.T) {
	var order []string
	record := func(name string) func() { return func() { order = append(order, name) } }
	svc := &Services{
		workers:             workerStops{mail: record("mail"), migrationGC: record("migration"), softDelete: record("soft delete")},
		recordRetentionStop: record("retention"), onClose: record("closed"),
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(svc.CloseAssembly)
		wg.Go(func() {
			if err := svc.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	require.Equal(t, []string{"mail", "migration", "soft delete", "retention", "closed"}, order)
	require.Empty(t, svc.workers)
}
