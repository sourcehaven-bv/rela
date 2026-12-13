//go:build postgres

package entitymanager_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
)

// TestApply_ConcurrentSmallPool pins that applies do not wait for each other
// forever when the pool has only two connections: one holds the write lock,
// and another waits for it.
func TestApply_ConcurrentSmallPool(t *testing.T) {
	f := newApplyFixture(t, openConcPGStore(t, concPGSchema(t)+" pool_max_conns=2"))
	ops := make([][]entitymanager.ApplyOp, 6)
	for i := range ops {
		ops[i] = f.propose(t, createTicket("Fresh"), relateOp(newID, "in_project", "P-1"),
			relateOp("T-1", "in_project", "P-1"), deleteOp(entity.Ref{ID: "T-3"}))
	}
	ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
	defer cancel()
	f.ctx = ctx
	var wg sync.WaitGroup
	for i := range ops {
		wg.Go(func() {
			_, err := f.apply(ops[i])
			assert.NotErrorIs(t, err, context.DeadlineExceeded)
		})
	}
	wg.Wait()
	assert.NoError(t, ctx.Err())
}
