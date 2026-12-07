//go:build !postgres && !memorybackend && !sqlite

package relaserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// gitCryptLocked is what a locked git-crypt checkout holds in place of the
// file: the magic header fsstore looks for, then ciphertext.
const gitCryptLocked = "\x00GITCRYPT\x00opaque ciphertext bytes"

const cfgTaskUnlocked = `---
id: TSK-001
type: task
title: Decrypted task
notes: readable again
state: done
---

Now readable.
`

// watchLimit bounds how long a test waits for the file watcher.
const watchLimit = 10 * time.Second

// readAs reads path as ada. It does not fail the test, so a poll can call
// it from another goroutine; ok is false unless the answer is 200.
func readAs(srv *server, path string) (body []byte, ok bool) {
	req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	req.Host = srv.addr
	req.Header.Set("Origin", "http://"+srv.addr)
	req.Header.Set("X-User", "ada")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec.Body.Bytes(), rec.Code == http.StatusOK
}

// awaitTask polls TSK-001 until done holds for it, and fails the test with
// msg when it does not within watchLimit.
func awaitTask(t *testing.T, srv *server, msg string, done func(v1.Entity) bool) v1.Entity {
	t.Helper()
	var last v1.Entity
	require.Eventually(t, func() bool {
		body, ok := readAs(srv, "/api/v1/tasks/TSK-001")
		var e v1.Entity
		if !ok || json.Unmarshal(body, &e) != nil {
			return false
		}
		last = e
		return done(e)
	}, watchLimit, 20*time.Millisecond, msg)
	return last
}

// awaitSearch polls the search for q until TSK-001 is in the hits or out
// of them, as found says, and fails the test with msg when it is not
// within watchLimit.
func awaitSearch(t *testing.T, srv *server, q string, found bool, msg string) {
	t.Helper()
	require.Eventually(t, func() bool {
		body, ok := readAs(srv, "/api/v1/_search?q="+q)
		return ok && strings.Contains(string(body), "TSK-001") == found
	}, watchLimit, 20*time.Millisecond, msg)
}

// TestWatcher_GitCryptLockAndUnlock pins that an entity file rewritten on
// disk while the server runs is picked up by the watcher without a
// restart (e2e git-crypt): a git-crypt blob turns the entity inaccessible
// and serves none of its old values, and the cleartext that `git-crypt
// unlock` writes back makes it readable with the new values. GET reads the
// file on every request, so only the search index proves that the watcher
// delivered each change.
func TestWatcher_GitCryptLockAndUnlock(t *testing.T) {
	srv, dir := configServer(t)
	file := filepath.Join(dir, "entities", "tasks", "TSK-001.md")
	readable := func(e v1.Entity) bool { return len(e.Inaccessible) == 0 }
	awaitTask(t, srv, "TSK-001 is not readable at the start", readable)
	awaitSearch(t, srv, "First", true, "the search does not find TSK-001 at the start")

	require.NoError(t, os.WriteFile(file, []byte(gitCryptLocked), 0o644))
	locked := awaitTask(t, srv, "TSK-001 did not turn inaccessible", func(e v1.Entity) bool { return !readable(e) })
	for name, old := range map[string]string{"title": "First", "notes": "hello", "state": "doing"} {
		require.NotEqual(t, old, locked.Properties[name], "the locked entity still serves its old %s", name)
	}
	awaitSearch(t, srv, "First", false, "the search index still finds the locked file by its old title")

	require.NoError(t, os.WriteFile(file, []byte(cfgTaskUnlocked), 0o644))
	e := awaitTask(t, srv, "TSK-001 did not turn readable again", readable)
	require.Equal(t, "Decrypted task", e.Properties["title"])
	require.Equal(t, "readable again", e.Properties["notes"])
	awaitSearch(t, srv, "Decrypted", true, "the search index did not pick up the unlocked file")
}
