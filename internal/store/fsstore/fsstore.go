// Package fsstore provides a filesystem-backed implementation of store.Store.
//
// # Architecture
//
// FSStore maintains a lightweight in-memory index (entity IDs+types, relation
// keys) and a property value cache. Full entity/relation data is loaded from
// disk on demand. Writes persist to the filesystem first, then update the
// in-memory index.
//
// # Concurrency
//
// All state is protected by a single [sync.RWMutex]. Write methods acquire
// mu.Lock; read methods acquire mu.RLock. File I/O happens under the lock
// to ensure index consistency with the filesystem. The entity-type
// schemas are the one exception: they are published through an atomic
// pointer, and [FSStore.SetSchemas] replaces them under the write locks.
//
// Event emission is called under mu.Lock. Subscribers receive events on
// buffered channels via non-blocking sends.
package fsstore

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/fswatch"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// recentHashCapacity bounds how many recently-written file hashes are
// kept in memory for self-echo filtering. Large enough to cover a full
// bulk import of a sizable project; still small enough to stay cheap.
const recentHashCapacity = 4096

// Config holds the configuration for creating a new FSStore.
//
// Rooted is the primary write/read surface — every data I/O flows
// through it, so path validation sits in one auditable place.
// FS remains for raw operations that legitimately need absolute
// paths (watcher self-echo reads from file-watcher events). It is expected
// to be the bottom-most FS — the one whose WriteFile puts bytes on disk
// (SafeFS in production, MemFS in tests) — because [New] installs the
// store's self-echo recorder on it through the postWriteObservable
// capability. Not enforced by the type system (a decorator that swallows
// OnPostWrite would look identical); the runtime consequence of an FS
// without the capability is that the store still opens (the CLI never
// watches) but [FSStore.StartWatching] returns
// [ErrWatchNeedsObservableFS] rather than deliver every self-write back
// as an external edit (BUG-S24X52).
//
// EntitiesKey/RelationsKey/AttachmentsKey/CacheKey are root-relative
// forward-slash keys (e.g. "entities", ".rela"), not absolute paths.
// They feed rooted.FS directly.
type Config struct {
	FS             storage.FS
	Rooted         *rooted.FS
	EntitiesKey    string
	RelationsKey   string
	AttachmentsKey string
	CacheKey       string // for pending-deletes.json and mentions-index.json
	// Schemas maps every entity type the metamodel declares to its
	// storage-relevant configuration (plural directory name + property
	// order). fsstore relies on this map being complete: directories
	// whose plural does not resolve to a known type are skipped at scan
	// time, and inaccessible-entity shells use the schema's
	// PropertyOrder to enumerate fields. Empty maps are rejected by
	// [New]. An empty Plural means "<type>s". Every plural must be one
	// plain directory name, unique across types.
	//
	// Writes of a type the map does not declare are refused, because
	// the scan on the next open would not find the file.
	// [FSStore.SetSchemas] replaces the map on a schema reload.
	//
	// In production this is built by app.buildSchemas from the loaded
	// metamodel.
	Schemas map[string]store.EntityTypeSchema
	// Observers are notified synchronously on entity writes (create, update,
	// delete, rename). They are NOT populated from existing entity files on
	// startup — callers that need that behavior can iterate ListEntities
	// after New returns and feed their observer directly.
	Observers []store.EntityObserver
}

// entityMeta is the lightweight in-memory representation of an entity
// state. The index key for a meta is stateKey(ID, Face) — the bare
// ID for the default state, the "ID@face" serialization otherwise —
// which is also the filename stem.
type entityMeta struct {
	ID   string
	Type string
	Face entity.Face // zero = default state
}

// relationMeta is the lightweight in-memory representation of a relation.
// FromFace is the state-specific tail (zero = default); it is part of
// the relation's identity and therefore of its index key and filename
// (relKey) — two edges on the same triple with different tails are two
// relations (TKT-DOFYR1).
type relationMeta struct {
	From     string
	Type     string
	To       string
	FromFace entity.Face
}

// stateKey is the index key and filename stem for an entity state:
// the bare id for the default state, the codec serialization otherwise.
func stateKey(id string, p entity.Face) string {
	return entity.FormatStateRef(id, p)
}

// relKey is the index key and filename stem for a relation. The FROM
// slot carries the tail face via the codec serialization; the
// face grammar forbids "--", so the key stays unambiguous.
func relKey(from string, fp entity.Face, relType, to string) string {
	return entity.FormatStateRef(from, fp) + "--" + relType + "--" + to
}

func (rm relationMeta) key() string {
	return relKey(rm.From, rm.FromFace, rm.Type, rm.To)
}

// attachMeta tracks attachment metadata in memory.
//
// sha256 describes the file as it was when size and modTime were read. A
// file this store did not write (present at open, or changed on disk
// since) gets its hash on the first list that finds the stat changed or
// the hash missing; see [FSStore.ListFamilyAttachments]. Index load stays
// stat-only so opening a store never reads attachment bytes.
type attachMeta struct {
	entityID string
	property string
	fileName string
	size     int64
	modTime  time.Time
	sha256   string
}

// FSStore is a filesystem-backed store implementation.
//
// TODO(TKT-N0IKN9): FSStore is over the 40-method load line (81 methods).
// Decompose; ratchet this number down as responsibilities move out.
// (84 → 95 with the Tx contract, TKT-GXHI8: each write method split into
// an exported txMu wrapper + unexported core so Tx callbacks can re-enter;
// 95 → 81 with the fileLayout + mdCodec extractions, TKT-Y683LJ.)
//
// The exported surface (33) is mostly the mandated store.Store interface (~28
// methods incl. Tx) plus the Formatter and watcher side-interfaces; consumers
// depend on store.Store directly by design (see ./AGENTS.md). Ratchet toward
// the interface size as the non-interface public methods
// (FormatEntity/Relation, Start/StopWatching) move to composed helpers.
//
// (95 → 102 / 33 → 34 with content states, TKT-DOFYR1: a per-face read
// (GetEntity on a Ref since TKT-KQXVF7) joined the mandated store.Store
// interface, and the state-family helpers — loadEntityMeta/loadRelationMeta/relationFileKeyMeta/
// stateFamily/emitFamilyDeleted/rewriteRelationFiles — serve that
// contract change. Interface growth, not internal sprawl; keep
// ratcheting the pre-existing surplus down per TKT-N0IKN9.)
//
// (+2 methods / +2 exported with per-face delete, TKT-C1XUA8:
// DeleteFace and DeleteRelationState joined the mandated store.Store
// interface. Required-interface exception, not accreted API — the counts
// ratchet only if store.Store itself narrows.)
//
// +1 (TKT-9KZGJO): per-face index notification joined the observer
// dispatch when indexers stopped skipping non-default faces. One
// method, on the store that already owns observer fan-out — not
// accreted API.
//
// The fileLayout + mdCodec extractions (TKT-Y683LJ) then moved the
// key-resolution and markdown-codec groups off FSStore, so the
// content-states surface above sits on a smaller base.
//
// (92 → 92 / 36 → 35, BUG-S24X52: exported RecordWrite deleted — New
// installs the unexported recordSelfWrite on the FS directly, so no
// external caller needs an entry point.)
//
// (92 → 93, TKT-A23L87: unexported forgetStates added — the entity-side
// counterpart to forgetRelations, so a partially-failed cascade delete can
// drop the index entries for states already off disk. It mutates the index
// (s.entities, s.entityOrder) under s.mu, so it belongs on the
// receiver rather than beside it.)
//
// +1 exported / +2 methods (TKT-34XS2R): UpdateEntityIf joined the mandated
// store.Store interface, and the conditional core it shares with the
// unconditional path is the second. Required-interface exception again — the
// CAS precondition has to be evaluated atomically with the write, so it
// cannot live anywhere but on the type that owns the write.
//
// -2 exported (TKT-KQXVF7): UpdateRelationState and
// DeleteRelationState folded into UpdateRelation and DeleteRelation, which
// now take an entity.RelationKey that carries the tail.
// +1 exported (soft delete): the SoftDelete accessor.
//
// +1 exported / +1 method (TKT-Q6AKUN): MentionSources, the optional
// store.MentionIndex capability. Its helpers are free functions in mentions.go.
//
// +1 exported (entity conversion): ReplaceEntityFamily is required by
// store.FamilyReplacer so a type change can replace all rows of one entity
// family under the same store transaction.
//
// SetSchemas (TKT-C2YVX1) is a needed exported method: a schema reload
// changes the layout and the index under the store's write locks.
//
// +1 exported / +1 method (TKT-GIAGLQ3): IDTakenFolded, required by
// store.FoldedIDReader in store.Store.
// +1 exported / +1 method (TKT-K5NDTA8): StoredSpellings, required by the same.
//
//plimsoll:max-methods=95
//plimsoll:max-exported-methods=40
type FSStore struct {
	// rooted is the validated-key I/O surface. Every read, write,
	// directory op, and remove that operates on files under the
	// project root flows through it — the rooted.FS.resolve() barrier
	// sits between callers and the underlying FS.
	rooted *rooted.FS

	// rawReader is the watcher's window into on-disk bytes for
	// self-echo hashing. Receives the file watcher's absolute paths, so it
	// cannot use rooted.FS (which takes keys).
	rawReader storage.FS

	// streamingSupported caches rooted.SupportsStreaming() to avoid
	// walking the decorator chain per attachment write.
	streamingSupported bool

	// layout resolves file keys, plural directory names, and property
	// order from the path/key/schema configuration. Its schemas change
	// only through SetSchemas.
	layout fileLayout

	// codec reads and writes entity/relation markdown files (including
	// git-crypt inaccessible-shell handling).
	codec mdCodec

	// Keys (root-relative forward-slash) for the non-layout subtrees.
	attachKey string
	cacheKey  string

	// txMu serializes an open Tx against ordinary writers: Tx holds it
	// for the whole callback, every exported write method takes it
	// briefly before mu (lock order: txMu → mu; see tx.go). Readers
	// never take it.
	txMu sync.Mutex

	// in-memory index
	mu            sync.RWMutex
	entities      map[string]entityMeta
	entityOrder   []string
	relations     map[string]relationMeta // key (from--type--to) → meta
	relationOrder []string
	attachments   map[string]attachMeta // "entityID/property" → meta
	// hashFlight shares one read between lists that hash the same file
	// version at once (see ListFamilyAttachments).
	hashFlight singleflight.Group
	// marked holds the soft-deleted families, out of the index above (see
	// softdelete.go). Nil until the first mark.
	marked map[string]*fsMarked
	// mentions is the backlink index (see mentions.go). Empty until the
	// first MentionSources call builds it.
	mentions mentionIndex

	// observers notified synchronously on entity writes
	observers []store.EntityObserver

	// event subscribers
	subscribers map[int]chan store.Event
	nextSubID   int

	// fs watcher (external-change detection). nil when not started.
	extWatcher *fswatch.Watcher

	// echoes tracks the hash of bytes most recently written by
	// this store so the external-change watcher can distinguish
	// its own writes (self-echoes) from genuine external edits.
	// Fed by the FS's post-write observer (installed in New) with
	// the bytes that landed on disk.
	echoes *echoTracker
	// echoWiringErr is nil when New installed the self-echo recorder
	// on the FS, else the error StartWatching returns: a watcher
	// without echo suppression is a bug, not a degraded mode
	// (BUG-S24X52). Immutable after New — read without mu.
	echoWiringErr error
	// unwireEchoes uninstalls the recorder; Close calls it so a
	// closed store stops feeding its LRU from a shared FS.
	// Nil: accepted — set only when wiring succeeded.
	unwireEchoes func()
}

// postWriteObservable is the capability fsstore needs from its FS to
// learn the bytes that actually landed on disk: SafeFS in production,
// MemFS in tests. Declared here, at the consumer, and discovered by
// type assertion in [New] so the wiring lives with the type that owns
// the echo tracker — the previous home (app.FSFactory) lost it in a
// refactor and nothing noticed (BUG-S24X52). The returned remover is
// what lets Close uninstall exactly this store's recorder.
type postWriteObservable interface {
	OnPostWrite(storage.WriteObserver) (remove func())
}

// compile-time interface check
var _ store.Store = (*FSStore)(nil)

// New creates a new filesystem-backed store. It scans the entities and
// relations directories to build the in-memory index, and loads or rebuilds
// the property value cache.
func New(cfg Config) (*FSStore, error) {
	if cfg.Rooted == nil {
		return nil, errors.New("fsstore: Config.Rooted must not be nil")
	}
	if cfg.FS == nil {
		return nil, errors.New("fsstore: Config.FS must not be nil")
	}
	if cfg.EntitiesKey == "" {
		return nil, errors.New("fsstore: Config.EntitiesKey must not be empty")
	}
	if cfg.RelationsKey == "" {
		return nil, errors.New("fsstore: Config.RelationsKey must not be empty")
	}
	schemas, err := normalizeSchemas(cfg.Schemas)
	if err != nil {
		return nil, err
	}

	layout := fileLayout{
		entitiesKey:  cfg.EntitiesKey,
		relationsKey: cfg.RelationsKey,
		schemas:      new(atomic.Pointer[schemaSet]),
		rooted:       cfg.Rooted,
	}
	layout.schemas.Store(&schemaSet{declared: schemas})

	s := &FSStore{
		rooted:             cfg.Rooted,
		rawReader:          cfg.FS,
		streamingSupported: cfg.Rooted.SupportsStreaming(),
		layout:             layout,
		codec:              mdCodec{rooted: cfg.Rooted, layout: layout},
		attachKey:          cfg.AttachmentsKey,
		cacheKey:           cfg.CacheKey,
		observers:          cfg.Observers,
		entities:           make(map[string]entityMeta),
		relations:          make(map[string]relationMeta),
		attachments:        make(map[string]attachMeta),
		subscribers:        make(map[int]chan store.Event),
		echoes:             newEchoTracker(recentHashCapacity),
	}

	s.cleanupTempFiles()

	if err := s.syncIndex(); err != nil {
		return nil, err
	}
	if err := applyPendingDeletes(s); err != nil {
		return nil, err
	}
	s.loadAttachmentsIndex()

	// Self-echo recording is installed here, not by the caller: the
	// watcher's correctness depends on it, and a construction site
	// that forgets is indistinguishable from one that works until the
	// watcher runs. Installed LAST so a failed open leaves nothing on
	// the caller's FS. An FS without the capability is tolerated at
	// open (CLI paths never watch) and refused at StartWatching.
	if obs, ok := cfg.FS.(postWriteObservable); ok {
		s.unwireEchoes = obs.OnPostWrite(s.recordSelfWrite)
	} else {
		s.echoWiringErr = ErrWatchNeedsObservableFS
	}

	return s, nil
}

// recordSelfWrite is the post-write observer New installs. It records
// only writes under this store's own entities/relations directories:
// the FS may be shared by several stores (rela-desktop project
// switches, a multi-project host), and a hash recorded for another
// store's file would be a wasted LRU slot at best and, for two stores
// over ONE root, would suppress the other store's genuine write as an
// echo. Two live stores over one root is unsupported regardless —
// their indexes diverge — but the recorder must not make it quieter.
func (s *FSStore) recordSelfWrite(path string, data []byte) {
	if s.isEntityPath(path) || s.isRelationPath(path) {
		s.echoes.Recorded(path, data)
	}
}

// loadAttachmentsIndex walks the attachments directory and populates
// in-memory metadata. Missing directory and read errors are swallowed
// — a partial index is preferable to failing the open.
//
// Size comes from fs.DirEntry.Info() so we never read the file
// contents during index load. Previously used s.bytes.ReadFile which
// pulled every attachment into memory on every store open.
func (s *FSStore) loadAttachmentsIndex() {
	if s.attachKey == "" {
		return
	}

	if _, err := s.rooted.Stat(s.attachKey); err != nil {
		return
	}

	entries, err := s.rooted.ReadDir(s.attachKey)
	if err != nil {
		return
	}

	for _, entityEntry := range entries {
		if !entityEntry.IsDir() {
			continue
		}
		entityID := entityEntry.Name()
		propEntries, err := s.rooted.ReadDir(path.Join(s.attachKey, entityID))
		if err != nil {
			continue
		}
		for _, propEntry := range propEntries {
			if !propEntry.IsDir() {
				continue
			}
			s.loadPropertyAttachments(entityID, propEntry.Name())
		}
	}
}

// loadPropertyAttachments indexes every attachment file under one
// entity/property directory. A property may hold multiple files; each is
// keyed by (entityID, property, fileName). Uploads in progress
// ([storage.IsAttachTempName]) are never indexed; a stale one is the
// leftover of a crash and is removed, by the same rule as
// cleanupTempFiles. A fresh one may be another process's upload, so it
// is left alone.
// Must be called with s.mu held.
func (s *FSStore) loadPropertyAttachments(entityID, prop string) {
	dirKey := path.Join(s.attachKey, entityID, prop)
	fileEntries, err := s.rooted.ReadDir(dirKey)
	if err != nil {
		return
	}
	now := time.Now()
	for _, fileEntry := range fileEntries {
		if fileEntry.IsDir() {
			continue
		}
		name := fileEntry.Name()
		if storage.IsAttachTempName(name) {
			if info, infoErr := fileEntry.Info(); infoErr == nil && storage.IsStaleTemp(info.ModTime(), now) {
				_ = s.rooted.Remove(path.Join(dirKey, name))
			}
			continue
		}
		info, err := fileEntry.Info()
		// coverage-ignore-start: defensive: DirEntry.Info() never fails for an entry just returned by ReadDir on
		// MemFS/OsFS; not injectable via
		// ErrorFS (Info is on the DirEntry, not the FS)
		if err != nil {
			continue
		}
		// coverage-ignore-end
		s.attachments[attachmentKey(entityID, prop, name)] = attachMeta{
			entityID: entityID,
			property: prop,
			fileName: name,
			size:     info.Size(),
			modTime:  info.ModTime(),
		}
	}
}

// LastModified returns the newest mtime across all entity and relation
// files, also folding in the entities/ and relations/ directory mtimes so
// that deletions (which remove files without touching other files) are
// still observable.
func (s *FSStore) LastModified(_ context.Context) (time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	newest := s.newestEntityFileMtime()
	for _, t := range []time.Time{
		s.newestRelationFileMtime(),
		s.entitiesDirMtime(),
		s.relationsDirMtime(),
	} {
		if t.After(newest) {
			newest = t
		}
	}
	return newest, nil
}

// notifyPut notifies all observers that an entity was created or updated.
// Every FACE is announced (TKT-9KZGJO): the search indexers key documents
// per face, so a state write indexes its own document instead of
// overwriting the default one. The Step 1 skip that dropped non-default
// faces here is gone.
func (s *FSStore) notifyPut(e *entity.Entity) {
	for _, o := range s.observers {
		_ = o.EntityPut(e)
	}
}

// notifyFaceDelete announces the removal of ONE face.
//
// The two observer kinds are mutually exclusive per call, per
// [store.FaceObserver]: a face-aware observer is told precisely which
// face went, while a bare-id observer hears nothing here — it is served
// by notifyLastFaceDelete once the family is empty, preserving the
// pre-worlds contract that a bare-id delete means "the entity is gone".
func (s *FSStore) notifyFaceDelete(id string, p entity.Face) {
	for _, o := range s.observers {
		if fo, ok := o.(store.FaceObserver); ok {
			_ = fo.EntityFaceDelete(id, p)
		}
	}
}

// notifyLastFaceDelete tells the bare-id observers the entity is gone.
// Face-aware observers are skipped: they already received one
// notifyFaceDelete per face and would otherwise see the last one twice.
func (s *FSStore) notifyLastFaceDelete(id string) {
	for _, o := range s.observers {
		if _, ok := o.(store.FaceObserver); ok {
			continue
		}
		_ = o.EntityDelete(id)
	}
}

// notifyRenamed fans out a rename to all observers. The rename code
// path emits this INSTEAD OF the EntityDelete(oldID)+EntityPut(renamed)
// pair — see store.EntityObserver.EntityRenamed.
func (s *FSStore) notifyRenamed(oldID string, renamed *entity.Entity) {
	for _, o := range s.observers {
		_ = o.EntityRenamed(oldID, renamed)
	}
}

// cleanupTempFiles removes orphaned temp files left by interrupted
// writes: names [storage.IsTempName] recognizes whose mtime is stale
// ([storage.IsStaleTemp]). A fresh temp file may belong to another
// process that shares the project and is between its write and its
// rename, so it is left alone; a later open removes it once it is old.
func (s *FSStore) cleanupTempFiles() {
	now := time.Now()
	for _, dirKey := range []string{s.layout.entitiesKey, s.layout.relationsKey} {
		// coverage-ignore-start: unreachable: cleanupTempFiles runs only from New, which rejects empty
		// EntitiesKey/RelationsKey before this loop
		if dirKey == "" {
			continue
		}
		// coverage-ignore-end
		var toRemove []string
		if err := s.rooted.Walk(dirKey, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil //nolint:nilerr // walker continuation on error is intentional
			}
			if !storage.IsTempName(p) {
				return nil
			}
			if info, infoErr := d.Info(); infoErr == nil && storage.IsStaleTemp(info.ModTime(), now) {
				toRemove = append(toRemove, p)
			}
			return nil
		}); err != nil {
			slog.Warn("fsstore: temp-file cleanup walk failed", "dir", dirKey, "err", err)
		}
		for _, p := range toRemove {
			_ = s.rooted.Remove(p)
		}
	}
}

// sortStateKeys sorts entity state keys ("id" or "id@face") by the
// (bare id, face) tuple, the ordering every entityOrder mutation
// uses (storeutil.SortedInsertFunc / SortedRemoveFunc with
// storeutil.CompareStateKeys).
//
// The index construction path (scanEntityDirs) must use the same
// comparator as the mutation paths or the slice is sorted one way and
// binary-searched another: SortedRemoveFunc then misses a key that is present and
// panics, on the ordinary default-world delete path after any process
// restart. Plain sortStrings is wrong here because '@' (0x40) sorts
// after the digits (0x30-0x39), so PAGE-10's family lands inside
// PAGE-1's. See storeutil.CompareStateKeys.
//
// relationOrder is NOT sorted with this — relations carry no face,
// so plain string order is correct there.
func sortStateKeys(keys []string) {
	slices.SortFunc(keys, storeutil.CompareStateKeys)
}

// sortStrings sorts a string slice in place.
func sortStrings(s []string) {
	if len(s) <= 1 {
		return
	}
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}
