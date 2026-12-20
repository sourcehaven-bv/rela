package appbuild

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/comments/filecomments"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// commentsDirName is the comment store's home inside the project's `.rela/`
// directory.
//
// Under `.rela/` rather than beside `entities/` because comments are not graph
// content: they should not appear as a sibling of the operator's data, and a
// project that never enables commenting should see nothing at all.
const commentsDirName = "comments"

// buildComments constructs the commentary service.
//
// Nil: returned when the metamodel declares no enabled `comments:` block —
// a genuinely nil *comments.Service, not a service over a no-op store. That is
// load-bearing in the same way versionServiceFor's nil is: the data-entry app
// nil-checks it to decide whether to serve the comment routes at all, so a
// disabled feature costs an operator no routes, no directory and no storage —
// which is what AC1 asks for. The backend argument is separately nil-accepting;
// see below.
//
// The backend is chosen by the RECIPE, which passes one in when its database
// should hold the comments (TKT-OGTVJW): postgres MUST, because filecomments is
// node-local and that build serves several processes from one database; sqlite
// does so commentary travels with rela.db, the same call versioning made.
//
// Nil backend: accepted, and selects filecomments — which stays correct for the
// fs, memory and desktop tiers, so those recipes pass nothing.
//
// Passed in rather than selected by a build tag here, because the choice needs
// the database HANDLE, which belongs to the recipe that opened it — the comment
// store shares that one pool rather than opening its own, exactly as the
// in-database search backend does.
func buildComments(
	fs storage.FS, paths *project.Context, meta *metamodel.Metamodel, backend comments.Store,
	hook comments.AddedHook,
) (*comments.Service, error) {
	if !metamodel.NewCommentPolicy(meta).Enabled() {
		return nil, nil //nolint:nilnil // a nil service IS the "feature disabled" signal; see the doc above.
	}

	store := backend
	if store == nil {
		if fs == nil || paths == nil || paths.CacheDir == "" {
			// Commenting is configured but there is nowhere to put the data. This
			// is a wiring failure, not a degradation: silently disabling a feature
			// the operator switched on would surface later as comments vanishing.
			return nil, errors.New("comments: enabled in the metamodel but no project cache directory is available")
		}
		locker, err := commentsLocker(fs, paths.CacheDir)
		if err != nil {
			return nil, fmt.Errorf("comments: %w", err)
		}
		fileStore, err := filecomments.New(fs, filepath.Join(paths.CacheDir, commentsDirName),
			filecomments.WithLocker(locker))
		if err != nil {
			return nil, fmt.Errorf("comments: %w", err)
		}
		store = fileStore
	}

	svc, err := comments.NewService(store, nil, comments.WithAddedHook(hook))
	if err != nil {
		return nil, fmt.Errorf("comments: %w", err)
	}
	return svc, nil
}

// commentsLockFile is the lock file every process that writes the comment
// files takes, next to the comments directory (see [filelock.Locker]).
const commentsLockFile = "comments.lock"

// commentsLocker returns the cross-process lock for the comment files on fs.
// Only an in-memory fs gets the process-private locker, as for piles
// ([pilesLocker]).
func commentsLocker(fs storage.FS, cacheDir string) (filecomments.Locker, error) {
	if inMemoryFS(fs) {
		return filelock.ProcessPrivate{}, nil
	}
	return filelock.New(filepath.Join(cacheDir, commentsLockFile))
}
