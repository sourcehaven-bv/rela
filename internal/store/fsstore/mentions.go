package fsstore

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/mentions"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const mentionIndexFile = "mentions-index.json"

// mentionIndex maps each state key to the targets its body mentions
// (TKT-Q6AKUN). It is built on the first [entityReads.MentionSources] call rather
// than at open, so a command that never asks for backlinks reads no bodies.
// Once built, writeEntity and the watcher keep it current.
//
// Entries are never trusted to be live: a delete, a soft delete and a
// rename all take the key out of s.entities, and the read keeps only keys
// still there. That is why the delete paths need no hook, and why an unmark
// brings a family's mentions back with no work.
//
// The build reads files without holding s.mu, so a first backlink read does
// not stall every other reader and writer. A write that lands meanwhile is
// recorded in notes and wins over what the build read.
type mentionIndex struct {
	// buildMu lets one build run at a time.
	buildMu sync.Mutex
	// entries is nil until built; notes is non-nil only while a build runs.
	// Both are guarded by s.mu.
	entries map[string]mentionEntry // state key → entry
	notes   map[string]mentionEntry
}

// mentionEntry is one file's targets and the stamp of the file they were
// read from. The stamp lets a later process reuse the entry from the
// persisted cache when the file has not changed since.
type mentionEntry struct {
	ModTime time.Time `json:"mtime"`
	Size    int64     `json:"size"`
	Targets []string  `json:"targets,omitempty"`
}

// MentionSources implements [store.MentionIndex].
func (s entityReads) MentionSources(
	_ context.Context, target string, after entity.Ref, limit int,
) ([]entity.Ref, error) {
	if limit <= 0 {
		return nil, store.ErrInvalidQuery
	}
	s.mu.RLock()
	built := s.mentions.entries != nil
	s.mu.RUnlock()
	if !built {
		s.buildMentionIndex()
	}

	s.mu.RLock()
	var out []entity.Ref
	for key, ent := range s.mentions.entries {
		meta, live := s.entities[key]
		if !live {
			continue
		}
		ref := entity.Ref{ID: meta.ID, Face: meta.Face}
		if after.ID != "" && entity.CompareRefs(ref, after) <= 0 {
			continue
		}
		if _, found := slices.BinarySearch(ent.Targets, target); found {
			out = append(out, ref)
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(out, entity.CompareRefs)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// buildMentionIndex reads the targets of every live and marked state,
// reusing entries from the persisted cache whose file stamp still matches.
// See [mentionIndex] for why it reads outside s.mu.
func (s *state) buildMentionIndex() {
	m := &s.mentions
	m.buildMu.Lock()
	defer m.buildMu.Unlock()

	s.mu.Lock()
	if m.entries != nil {
		s.mu.Unlock()
		return // another caller built it while this one waited
	}
	m.notes = make(map[string]mentionEntry)
	// Marked families are indexed too: their files stay on disk, and an
	// unmark must find their entries already there.
	metas := make([]entityMeta, 0, len(s.entities))
	for _, meta := range s.entities {
		metas = append(metas, meta)
	}
	metas = append(metas, s.markedEntityMetas()...)
	s.mu.Unlock()

	cached := s.loadMentionCache()
	entries := make(map[string]mentionEntry, len(metas))
	reread := 0
	for _, meta := range metas {
		key := stateKey(meta.ID, meta.Face)
		info, err := s.rooted.Stat(s.layout.entityFileKey(meta.Type, key))
		if err != nil {
			continue
		}
		if c, ok := cached[key]; ok && c.Size == info.Size() && c.ModTime.Equal(info.ModTime()) {
			entries[key] = c
			continue
		}
		e, err := s.loadEntityMeta(meta)
		if err != nil {
			slog.Warn("fsstore: skipping unreadable entity in mention index", "key", key, "error", err)
			continue
		}
		reread++
		entries[key] = mentionEntry{
			ModTime: info.ModTime(), Size: info.Size(), Targets: mentions.Index(e.Content),
		}
	}
	if reread > 0 {
		// Saved before the notes are merged: a noted entry has no stamp to
		// match a file against.
		s.saveMentionCache(entries)
	}

	s.mu.Lock()
	maps.Copy(entries, m.notes)
	m.entries, m.notes = entries, nil
	s.mu.Unlock()
}

// noteMentions records e's targets after a write. Before the first build it
// is a no-op, since the build reads every file anyway. The entry carries no
// file stamp, so a later process rereads that file rather than trusting the
// cache. Caller must hold s.mu.
func (s *state) noteMentions(e *entity.Entity) {
	ent := mentionEntry{Targets: mentions.Index(e.Content)}
	key := stateKey(e.ID, e.Face)
	switch {
	case s.mentions.entries != nil:
		s.mentions.entries[key] = ent
	case s.mentions.notes != nil:
		s.mentions.notes[key] = ent
	}
}

func (s *state) loadMentionCache() map[string]mentionEntry {
	if s.cacheKey == "" {
		return nil
	}
	data, err := s.codec.readDataFile(path.Join(s.cacheKey, mentionIndexFile))
	if err != nil {
		return nil
	}
	var entries map[string]mentionEntry
	if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	return entries
}

// saveMentionCache persists entries. A failure only costs the next process
// a reread, so it is logged, not returned.
func (s *state) saveMentionCache(entries map[string]mentionEntry) {
	if s.cacheKey == "" {
		return
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return
	}
	if err := s.rooted.WriteFile(path.Join(s.cacheKey, mentionIndexFile), data, 0o644); err != nil {
		slog.Warn("fsstore: could not persist the mention index", "error", err)
	}
}

// rewriteMentions makes every live body that mentions oldID name newID
// instead, as [store.EntityWriter.RenameFamily] requires of a store without
// [store.RetiredIDs] (TKT-J6GISC3). The project is in version control, so
// the edit is visible and revertible there. Like the relation re-key it runs
// below the ACL; the entitymanager audits each rewritten row.
//
// It runs after the rename took effect, so it is best effort: a body it
// cannot read or write is logged and skipped, and the rename still succeeds.
//
// It reads the mention index, so the caller must have built it before taking
// s.mu. A body whose mentions exceed [mentions.MaxTargets] is found only if
// oldID is among the indexed ones. Soft-deleted bodies are left alone. It
// returns the rewritten rows. Caller holds s.mu.
func (s writer) rewriteMentions(oldID, newID string) []entity.MentionRewrite {
	var keys []string
	for key, ent := range s.mentions.entries {
		if _, live := s.entities[key]; !live {
			continue
		}
		if _, found := slices.BinarySearch(ent.Targets, oldID); found {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var rewritten []entity.MentionRewrite
	for _, key := range keys {
		meta := s.entities[key]
		e, err := s.loadEntityMeta(meta)
		if err != nil {
			slog.Warn("fsstore: rename left a mention unrewritten",
				"old_id", oldID, "new_id", newID, "entity", key, "err", err)
			continue
		}
		content, changed := mentions.Rewrite(e.Content, oldID, newID)
		if !changed {
			continue
		}
		stored := e.Clone()
		stored.Content = content
		stored.UpdatedAt = time.Now()
		if err := s.writeEntity(stored); err != nil {
			slog.Warn("fsstore: rename left a mention unrewritten",
				"old_id", oldID, "new_id", newID, "entity", key, "err", err)
			continue
		}
		rewritten = append(rewritten, entity.MentionRewrite{ID: stored.ID, Type: stored.Type, Face: stored.Face})
		s.notifyPut(stored)
		s.emit(store.Event{
			Op:         store.EventEntityUpdated,
			EntityType: stored.Type,
			EntityID:   stored.ID,
			Face:       stored.Face,
		})
	}
	return rewritten
}
