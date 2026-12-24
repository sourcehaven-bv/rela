package fsstore

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/fswatch"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// Subscribe registers a new event subscriber with the given buffer size.
// Events are delivered on a best-effort basis: if the subscriber's channel
// is full, events are dropped silently.
func (s lifecycle) Subscribe(bufSize int) (events <-chan store.Event, cancel func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ch := make(chan store.Event, bufSize)
	id := s.nextSubID
	s.nextSubID++
	s.subscribers[id] = ch

	cancel = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(ch)
		}
	}
	return ch, cancel
}

// emit sends an event to all subscribers. Non-blocking: drops if full.
// Must be called under mu.Lock.
func (s *state) emit(ev store.Event) {
	for _, ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Close shuts down the store, closes all subscriber channels, and
// uninstalls the self-echo recorder from the FS so a store that outlives
// this one on the same FS is the only one fed.
func (s lifecycle) Close() error {
	s.watcher.StopWatching()
	if s.watcher.unwireEchoes != nil {
		s.watcher.unwireEchoes()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for id, ch := range s.subscribers {
		close(ch)
		delete(s.subscribers, id)
	}
	return nil
}

// --- external-change watcher ---

// externalWatcher reconciles edits made outside the store API into the
// shared [state], and tells them apart from the store's own writes.
type externalWatcher struct {
	*state

	// rawReader is the watcher's window into on-disk bytes for
	// self-echo hashing. Receives the file watcher's absolute paths, so it
	// cannot use rooted.FS (which takes keys).
	rawReader storage.FS

	// extWatcher is nil when not started. Guarded by mu.
	extWatcher *fswatch.Watcher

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

// ErrWatchNeedsObservableFS is returned by StartWatching when the
// store's FS offered no post-write observer at New (see Config.FS).
// Without one the watcher cannot tell its own writes from external
// edits and would re-deliver every store write as an Updated event,
// so it refuses to start rather than run degraded (BUG-S24X52).
var ErrWatchNeedsObservableFS = errors.New(
	"fsstore: StartWatching requires an FS with a post-write observer (SafeFS or MemFS); " +
		"wrap the FS with storage.NewSafeFS at the entry point")

// StartWatching begins watching the entities and relations directories for
// external file changes (edits made outside the store API). Detected
// changes are reconciled into the in-memory index and re-emitted as
// store.Events. Self-writes are suppressed via the echoTracker, which
// New feeds from the FS's post-write observer; an FS without one makes
// this return [ErrWatchNeedsObservableFS].
//
// Calling StartWatching more than once is a no-op after the first call.
//
// coverage-ignore-func: requires real filesystem events via the file watcher
func (s *externalWatcher) StartWatching() error {
	if s.echoWiringErr != nil {
		return s.echoWiringErr
	}
	// coverage-ignore-start: os-fs-event: builds absolute dirs and starts a real file watcher; exercised only with
	// live filesystem events
	// (already carries coverage-ignore)
	s.mu.Lock()
	if s.extWatcher != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	var dirs []string
	if abs := s.layout.absPath(s.layout.entitiesKey); abs != "" {
		dirs = append(dirs, abs)
	}
	if abs := s.layout.absPath(s.layout.relationsKey); abs != "" {
		dirs = append(dirs, abs)
	}
	if len(dirs) == 0 {
		return nil
	}

	w, err := fswatch.New(fswatch.Config{
		Dirs:       dirs,
		Extensions: []string{".md"},
		Debounce:   200 * time.Millisecond,
		SkipHidden: true,
		OnChange: func(events []fswatch.Event) {
			s.handleExternalEvents(events)
		},
	})
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.extWatcher = w
	s.mu.Unlock()

	go w.Start()
	return nil
	// coverage-ignore-end
}

// StopWatching stops the external-change watcher if one is running.
func (s *externalWatcher) StopWatching() {
	s.mu.Lock()
	w := s.extWatcher
	s.extWatcher = nil
	s.mu.Unlock()
	if w != nil {
		w.Stop()
	}
}

// handleExternalEvents reconciles a batch of filesystem events against the
// in-memory index and emits store.Events for anything that isn't a
// self-echo of our own write.
func (s *externalWatcher) handleExternalEvents(events []fswatch.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, ev := range events {
		s.handleExternalEvent(ev)
	}
}

// handleExternalEvent dispatches a single event to the entity or relation
// path. Must be called under mu.Lock.
func (s *externalWatcher) handleExternalEvent(ev fswatch.Event) {
	if !strings.HasSuffix(ev.Path, ".md") {
		return
	}
	switch {
	case s.isEntityPath(ev.Path):
		s.reconcileEntityPath(ev.Path)
	case s.isRelationPath(ev.Path):
		s.reconcileRelationPath(ev.Path)
	}
}

// isEntityPath reports whether path lives under the entities directory.
// path is absolute (from the file watcher); converted via absPath(entitiesKey).
func (s *externalWatcher) isEntityPath(path string) bool {
	abs := s.layout.absPath(s.layout.entitiesKey)
	return abs != "" && hasPathPrefix(path, abs)
}

// isRelationPath reports whether path lives under the relations directory.
func (s *externalWatcher) isRelationPath(path string) bool {
	abs := s.layout.absPath(s.layout.relationsKey)
	return abs != "" && hasPathPrefix(path, abs)
}

// hasPathPrefix reports whether path is inside dir (as a prefix, with
// a path separator boundary). Handles trailing separators in dir.
func hasPathPrefix(path, dir string) bool {
	dir = strings.TrimRight(dir, string(filepath.Separator))
	if !strings.HasPrefix(path, dir) {
		return false
	}
	rest := path[len(dir):]
	return rest != "" && rest[0] == filepath.Separator
}

// reconcileEntityPath handles a change event for an entity file. Must be
// called under mu.Lock.
func (s *externalWatcher) reconcileEntityPath(path string) {
	rawData, readErr := s.rawReader.ReadFile(path)
	if readErr != nil {
		s.handleEntityRemoval(path)
		return
	}

	// Self-echo detection compares the on-disk bytes against the
	// hash recorded by SafeFS.OnPostWrite when fsstore itself wrote
	// this path.
	if s.echoes.IsEcho(path, rawData) {
		return // self-echo
	}
	if stem, ok := s.entityStemFromPath(path); ok && staleCaseAlias(s, s.entities, stem, path) {
		return
	}

	e, err := s.parseEntityFromPath(rawData, path)
	if err != nil {
		return
	}
	// The file must sit where reads look for it: in the directory of a
	// declared type that matches its frontmatter, under a name whose id
	// matches its frontmatter id. Otherwise the entity would be indexed
	// with content from one file while reads and deletes use another, or
	// none at all. The open scan does not index such files either.
	stemID, ptr, dirType, ok := s.entityIdentityFromPath(path)
	if !ok || dirType != e.Type || stemID != e.ID {
		slog.Warn("fsstore: skipping entity file that is not at its own path",
			"path", path, "type", e.Type, "id", e.ID, "directory_type", dirType, "file_id", stemID)
		return
	}
	// The filename stem is authoritative for the face (TKT-DOFYR1):
	// a state file's frontmatter carries only the bare id.
	e.Face = ptr

	meta := entityMeta{ID: e.ID, Type: e.Type, Face: e.Face}
	// Before any side effect: a same-id file under another type must not
	// reach the mention index, the soft-deleted family or the index.
	if other, conflict := s.idOwnedElsewhere(path, meta); conflict {
		slog.Warn("fsstore: skipping entity file whose id belongs to another type",
			"path", path, "id", stateKey(e.ID, e.Face), "type", e.Type, "owner_type", other)
		return
	}

	s.echoes.Recorded(path, rawData)
	// Before the marked check: a soft-deleted family's edit must be indexed
	// too, or an unmark would bring back the targets of the old body.
	s.noteMentions(e)
	if s.watchMarkedEntity(meta, false) {
		return // soft-deleted: the edit stays hidden with its family
	}

	key := stateKey(e.ID, e.Face)
	_, known := s.entities[key]
	s.entities[key] = entityMeta{ID: e.ID, Type: e.Type, Face: e.Face}
	if !known {
		s.entityOrder = storeutil.SortedInsertFunc(s.entityOrder, key, storeutil.CompareStateKeys)
	}
	s.notifyPut(e)

	op := store.EventEntityUpdated
	if !known {
		op = store.EventEntityCreated
	}
	s.emit(store.Event{Op: op, EntityType: e.Type, EntityID: e.ID, Face: e.Face})
}

// handleEntityRemoval handles the disappearance of an entity file.
// Must be called under mu.Lock.
func (s *externalWatcher) handleEntityRemoval(path string) {
	s.echoes.Forget(path)

	stem, ok := s.entityStemFromPath(path)
	if !ok {
		return
	}
	// The stem IS the state key ("id" or "id@face"). Only the removal
	// of the entry's own file counts: a stray copy of the same name in
	// another directory going away leaves the real file, and the entry.
	meta, known := s.entities[stem]
	if !known {
		id, face, dirType, ok := s.entityIdentityFromPath(path)
		if !ok {
			return
		}
		removed := entityMeta{ID: id, Type: dirType, Face: face}
		if _, conflict := s.idOwnedElsewhere(path, removed); !conflict {
			s.watchMarkedEntity(removed, true)
		}
		return
	}
	if !s.ownPath(path, meta) {
		return
	}

	delete(s.entities, stem)
	s.entityOrder = storeutil.SortedRemoveFunc(s.entityOrder, stem, storeutil.CompareStateKeys)
	// Face-aware observers can evict exactly the removed face. Bare-id
	// observers still cannot address one, so they hear a delete only for
	// the default face — evicting the whole entity because a sibling
	// state's file vanished would drop a document that is still live.
	s.notifyFaceDelete(meta.ID, meta.Face)
	if meta.Face.IsImplicit() {
		s.notifyLastFaceDelete(meta.ID)
	}
	s.emit(store.Event{Op: store.EventEntityDeleted, EntityType: meta.Type, EntityID: meta.ID, Face: meta.Face})
}

// idOwnedElsewhere reports whether meta's id belongs to an entity of
// another type: a live entry stored at another path, or a soft-deleted
// family holding another type. It returns that type. A file at path is
// then a stray copy and must change nothing. Caller holds mu.
func (s *externalWatcher) idOwnedElsewhere(path string, meta entityMeta) (string, bool) {
	if live, ok := s.entities[stateKey(meta.ID, meta.Face)]; ok && !s.ownPath(path, live) {
		return live.Type, true
	}
	if fam, ok := s.markedFamilyOf(meta.ID); ok {
		for _, m := range fam.entities {
			if m.Type != meta.Type {
				return m.Type, true
			}
		}
	}
	return "", false
}

// ownPath reports whether path is the file meta's entity is stored in.
func (s *externalWatcher) ownPath(path string, meta entityMeta) bool {
	own := s.layout.absPath(s.layout.entityFileKey(meta.Type, stateKey(meta.ID, meta.Face)))
	return own != "" && filepath.Clean(own) == filepath.Clean(path)
}

// entityStemFromPath extracts the filename stem — the STATE KEY, "id"
// or "id@face" — from a file path under the entities directory:
// entitiesDir/<plural>/<stem>.md.
func (s *externalWatcher) entityStemFromPath(path string) (string, bool) {
	base := filepath.Base(path)
	if !strings.HasSuffix(base, ".md") {
		return "", false
	}
	return strings.TrimSuffix(base, ".md"), true
}

// entityIdentityFromPath extracts the bare entity ID, the state
// face, and the entity type from a file path under
// entitiesDir/<plural>/<stem>.md. The plural directory name is mapped
// back to the entity type via the configured schemas. Returns ok=false
// if the path doesn't have the expected shape, the stem doesn't parse
// as a state reference, or the plural doesn't map to a known type.
func (s *externalWatcher) entityIdentityFromPath(path string) (id string, ptr entity.Face, entityType string, ok bool) {
	stem, ok := s.entityStemFromPath(path)
	if !ok {
		return "", "", "", false
	}
	id, ptr, err := entity.ParseStateRef(stem)
	if err != nil {
		return "", "", "", false
	}
	parent := filepath.Base(filepath.Dir(path))
	if parent == "" {
		return "", "", "", false
	}
	pluralToType := s.layout.buildPluralToTypeMap()
	entityType = s.layout.resolveEntityType(parent, pluralToType)
	if entityType == "" {
		return "", "", "", false
	}
	return id, ptr, entityType, true
}

// reconcileRelationPath handles a change event for a relation file. Must
// be called under mu.Lock.
func (s *externalWatcher) reconcileRelationPath(path string) {
	base := filepath.Base(path)
	if !strings.HasSuffix(base, ".md") {
		return
	}
	fromSlot, relType, to := parseRelationFilename(strings.TrimSuffix(base, ".md"))
	if fromSlot == "" || relType == "" || to == "" {
		return
	}
	// The FROM slot may carry a tail face ("id@face", TKT-DOFYR1).
	from, fp, refErr := entity.ParseStateRef(fromSlot)
	if refErr != nil {
		return
	}
	rm := relationMeta{From: from, Type: relType, To: to, FromFace: fp}
	key := rm.key()

	data, readErr := s.rawReader.ReadFile(path)
	if readErr != nil {
		s.handleRelationRemoval(path, key, rm)
		return
	}

	if s.echoes.IsEcho(path, data) {
		return
	}
	if staleCaseAlias(s, s.relations, key, path) {
		return
	}
	// Encrypted relation files participate in the index by filename
	// but their bodies are unreadable; the reconcile path is otherwise
	// identical because we don't index per-property values for relations.
	s.echoes.Recorded(path, data)

	_, known := s.relations[key]
	if !known && s.watchMarkedRelation(rm, false) {
		return // touches a soft-deleted entity: stays hidden with it
	}
	if !known {
		s.relations[key] = rm
		s.relationOrder = storeutil.SortedInsert(s.relationOrder, key)
	}

	op := store.EventRelationUpdated
	if !known {
		op = store.EventRelationCreated
	}
	s.emit(store.Event{Op: op, RelationType: relType, From: from, To: to, Face: fp})
}

// handleRelationRemoval handles the disappearance of a relation file.
// Must be called under mu.Lock.
func (s *externalWatcher) handleRelationRemoval(path, key string, rm relationMeta) {
	s.echoes.Forget(path)

	if _, known := s.relations[key]; !known {
		s.watchMarkedRelation(rm, true)
		return
	}
	delete(s.relations, key)
	s.relationOrder = storeutil.SortedRemove(s.relationOrder, key)
	s.emit(store.Event{
		Op: store.EventRelationDeleted, RelationType: rm.Type,
		From: rm.From, To: rm.To, Face: rm.FromFace,
	})
}

// parseEntityFromPath parses raw bytes from a watcher event into an
// entity. Encrypted files are recognized at this boundary and returned
// as inaccessible-entity shells, mirroring the regular read path
// (readEntityFile) so the watcher does not have to know about
// git-crypt directly.
func (s *externalWatcher) parseEntityFromPath(data []byte, path string) (*entity.Entity, error) {
	if isGitCryptEncrypted(data) {
		id, ptr, entityType, ok := s.entityIdentityFromPath(path)
		if !ok {
			return nil, errors.New("encrypted entity file: cannot derive id/type from path")
		}
		key := s.layout.entityFileKey(entityType, stateKey(id, ptr))
		shell := s.codec.buildInaccessibleEntity(key, id, entityType, entity.InaccessibleReasonGitCrypt)
		shell.Face = ptr
		return shell, nil
	}
	doc, err := parseDocument(string(data))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	id := doc.getString("id")
	entityType := doc.getString("type")
	if id == "" || entityType == "" {
		return nil, errors.New("entity file missing id or type")
	}
	e := entity.New(id, entityType)
	e.Content = doc.content
	for key, value := range doc.frontmatter {
		if entity.IsEntityPropertyKey(key) {
			e.Properties[key] = entity.CloneValue(value)
		}
	}
	return e, nil
}

// staleCaseAlias reports whether path is an old spelling of a file the
// index holds under another case (BUG-XU5O0WO). After a case-only rename a
// case-insensitive disk still opens the old name, so its event must not
// index it again: a later delete of that ghost would remove the real file.
// An event for an unknown key scans the whole index for a case variant;
// the directory is listed only when one is found.
func staleCaseAlias[V any](s *externalWatcher, index map[string]V, key, path string) bool {
	if _, ok := index[key]; ok {
		return false
	}
	variant := false
	for k := range index {
		if strings.EqualFold(k, key) {
			variant = true
			break
		}
	}
	if !variant {
		return false
	}
	entries, err := s.rawReader.ReadDir(filepath.Dir(path))
	if err != nil {
		return false
	}
	base := filepath.Base(path)
	for _, e := range entries {
		if e.Name() == base {
			return false
		}
	}
	return true
}
