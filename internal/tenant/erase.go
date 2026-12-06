package tenant

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrTenantInUse reports that the tenant's lock is held: a server has the
// tenant open, or another erasure of it is running. [Erase] refuses rather
// than drop a schema under a live store.
var ErrTenantInUse = errors.New("tenant: locked: open in a running server or being erased")

// ErrPublicHasTables reports that the `public` schema holds tables. Every
// tenant connection has `public` on its `search_path`, so a server that still
// had the tenant open would read and write those tables once the tenant's
// schema is gone. [Erase] refuses rather than risk that.
var ErrPublicHasTables = errors.New("tenant: the public schema holds tables, which a server that still " +
	"had the tenant open would fall back to")

// AuditRoot returns the directory under a project's cache directory that
// held one JSONL audit sink per tenant, each named after its schema
// (TKT-SNVR8UV). Tenants now write to the database audit log in their schema
// (TKT-USQBMG6); [Erase] still removes what a tenant left here.
func AuditRoot(cacheDir string) string {
	return filepath.Join(cacheDir, "audit", "tenants")
}

// ErrObjectStorageNeeded reports a tenant whose attachment bytes are in
// object storage, erased without object storage configured. [Erase] refuses
// rather than drop the schema and leave the objects behind.
var ErrObjectStorageNeeded = errors.New("tenant: the tenant has attachment bytes in object storage; " +
	"set the same RELA_S3_* variables the servers use and run the command again")

// Erasure reports what [Erase] removed.
type Erasure struct {
	// SchemaDropped is false when the schema did not exist, for example on
	// a second run after an erasure that already dropped it.
	SchemaDropped bool
	// AuditRemoved is false when the tenant had no audit directory. The
	// database audit log is a table in the schema and goes with it
	// (TKT-USQBMG6); the directory only holds JSONL written before that.
	AuditRemoved bool
	// ObjectsDeleted counts the attachment objects removed from object
	// storage. Zero when none is configured or none was left.
	ObjectsDeleted int
}

// ObjectEraser deletes every object a tenant schema owns in object storage
// and returns how many it deleted. scopeID is the schema's object scope id,
// read before the drop. It must be safe to repeat.
type ObjectEraser func(ctx context.Context, scopeID, schema string) (int, error)

// Erase removes all of one tenant's data (TKT-TNERAS): its schema, dropped
// with everything in it, and its audit directory under auditRoot.
//
// A schema holds everything the store keeps for a tenant: entities,
// relations, attachment bytes, search, version history, jobs, leases and
// piles. Attachment bytes in object storage are the exception: objects
// deletes them under the tenant lock, before the schema goes, because once
// the schema is gone no garbage collection can find them. objects is nil
// when there is no object storage. The audit sink is the one store outside it, which is why it is a
// directory per tenant. Backups are outside both; see the erasure section of
// the PostgreSQL backend guide.
//
// The order is the safe one. The schema goes first, under an exclusive lock
// that every open tenant holds shared, so a server that has the tenant open
// makes this return [ErrTenantInUse] and a server that tries to open it
// meanwhile is refused. The audit directory goes second, so a failed drop
// leaves the record of what the tenant did beside the data it describes.
//
// Rerunning after a partial erasure is safe: a missing schema or directory
// is not an error.
//
// Call it through [Provisioner.Erase], which first sets the tenant's status
// to erasing so that no server serves it any more.
func Erase(ctx context.Context, t Tenant, auditRoot string, objects ObjectEraser) (Erasure, error) {
	if err := t.validate(); err != nil {
		return Erasure{}, fmt.Errorf("tenant: erase: %w", err)
	}
	if auditRoot == "" {
		return Erasure{}, errors.New("tenant: erase: audit root is required")
	}
	var out Erasure
	dropped, deleted, err := dropSchema(ctx, t.DSN, t.Schema, objects)
	out.ObjectsDeleted = deleted
	if err != nil {
		return out, fmt.Errorf("tenant: erase org_id %q: %w", t.OrgID, err)
	}
	out.SchemaDropped = dropped
	// The schema name passed checkSchemaName (validate above), so it is a
	// single path element and cannot leave auditRoot.
	dir := filepath.Join(auditRoot, t.Schema)
	switch fi, err := os.Lstat(dir); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return out, fmt.Errorf("tenant: erase org_id %q: check audit directory: %w", t.OrgID, err)
	case fi.Mode()&os.ModeSymlink != 0:
		// Removing the link would leave the records it points at and still
		// report them removed.
		return out, fmt.Errorf("tenant: erase org_id %q: audit directory %s is a symlink; "+
			"remove what it points to, then the link", t.OrgID, dir)
	default:
		if err := os.RemoveAll(dir); err != nil {
			return out, fmt.Errorf("tenant: erase org_id %q: remove audit directory: %w", t.OrgID, err)
		}
		out.AuditRemoved = true
	}
	return out, nil
}
