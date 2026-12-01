//go:build sqlite

package localproject

import (
	"errors"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

// DocumentsSupported reports true: the sqlite build opens documents.
func DocumentsSupported() bool { return true }

// inUse marks a database lock held by another handle with [ErrInUse].
func inUse(err error) error {
	if err != nil && errors.Is(err, sqlitedb.ErrInUse) && !errors.Is(err, ErrInUse) {
		return fmt.Errorf("%w: %w", ErrInUse, err)
	}
	return err
}
