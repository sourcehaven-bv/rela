//go:build !postgres

package cli

import (
	"context"
	"errors"
)

func runDBJobs(context.Context) error {
	return errors.New("db jobs requires the PostgreSQL build with a durable background queue")
}
