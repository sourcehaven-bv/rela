package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// readOnlyMode is the mode Stat reports for a file in the tree.
const readOnlyMode os.FileMode = 0o444

// errUnsupported is returned by the directory methods of [TreeFS].
var errUnsupported = errors.New("git: tree filesystem supports file reads only")

// validRef allows the characters of git revision syntax (names, ~N, ^N,
// @{...}) and refuses a leading dash, so a ref cannot act as an option.
var validRef = regexp.MustCompile(`^[A-Za-z0-9_./@{}~^][A-Za-z0-9_./@{}~^-]{0,254}$`)

// gitTimeout bounds each git invocation.
const gitTimeout = 30 * time.Second

// TreeFS serves files as they are in one commit. Paths are host paths under
// the repository's worktree; TreeFS maps them to paths in the commit tree.
// Every write returns [storage.ErrReadOnly], and directory listing is not
// supported: callers such as the metamodel loader only read named files.
//
// It runs the git binary rather than go-git, which refuses repositories
// that use extensions such as worktreeConfig.
type TreeFS struct {
	ctx    context.Context //nolint:containedctx // storage.FS methods take no ctx; bound once at open
	root   string
	ref    string
	commit string
	env    []string
}

// OpenTreeFS opens the git repository that contains dir and resolves ref,
// which is any revision git understands (HEAD, a branch, a tag, a hash).
// env is the environment every git process gets; the caller withholds secrets.
func OpenTreeFS(ctx context.Context, dir, ref string, env []string) (*TreeFS, error) {
	if !validRef.MatchString(ref) {
		return nil, fmt.Errorf("git: invalid ref %q", ref)
	}
	top, err := runGit(ctx, env, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("git: %s is not in a git repository: %w", dir, err)
	}
	commit, err := runGit(ctx, env, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("git: %q does not name a commit", ref)
	}
	root, err := canonical(strings.TrimSpace(string(top)))
	if err != nil {
		return nil, err
	}
	return &TreeFS{ctx: ctx, env: env, root: root, ref: ref, commit: strings.TrimSpace(string(commit))}, nil
}

func runGit(parent context.Context, env []string, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return out, nil
}

func canonical(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

// treePath maps a host path to a slash path in the tree. A path outside the
// worktree is reported as not existing.
func (t *TreeFS) treePath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	dir, err := canonical(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(t.root, filepath.Join(dir, filepath.Base(abs)))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", &iofs.PathError{Op: "open", Path: p, Err: iofs.ErrNotExist}
	}
	return filepath.ToSlash(rel), nil
}

// ReadFile returns the file's content at the ref. Only a path git lists as
// absent is [iofs.ErrNotExist]; any other git failure is returned as is.
func (t *TreeFS) ReadFile(p string) ([]byte, error) {
	tp, _, err := t.lookup(p)
	if err != nil {
		return nil, err
	}
	out, err := runGit(t.ctx, t.env, t.root, "cat-file", "blob", "--end-of-options", t.commit+":"+tp)
	if err != nil {
		return nil, fmt.Errorf("git: read %s at %s: %w", tp, t.ref, err)
	}
	return out, nil
}

// lookup finds a blob in the commit tree and returns its tree path and size.
func (t *TreeFS) lookup(p string) (treePath string, size int64, err error) {
	tp, terr := t.treePath(p)
	if terr != nil {
		return "", 0, terr
	}
	out, err := runGit(t.ctx, t.env, t.root, "ls-tree", "-l", "-z", t.commit, "--", tp)
	if err != nil {
		return "", 0, fmt.Errorf("git: list %s at %s: %w", tp, t.ref, err)
	}
	fields := strings.Fields(strings.SplitN(string(out), "\t", 2)[0])
	if len(fields) != 4 || fields[1] != "blob" {
		return "", 0, &iofs.PathError{Op: "open", Path: p, Err: iofs.ErrNotExist}
	}
	size, err = strconv.ParseInt(fields[3], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("git: size of %s: %w", tp, err)
	}
	return tp, size, nil
}

// Open returns a reader over the file's content at the ref.
func (t *TreeFS) Open(p string) (io.ReadCloser, error) {
	b, err := t.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

// Stat reports a file at the ref.
func (t *TreeFS) Stat(p string) (os.FileInfo, error) {
	_, size, err := t.lookup(p)
	if err != nil {
		return nil, err
	}
	return treeFileInfo{name: filepath.Base(p), size: size}, nil
}

func (t *TreeFS) WriteFile(string, []byte, os.FileMode) error { return storage.ErrReadOnly }

func (t *TreeFS) Remove(string) error { return storage.ErrReadOnly }

func (t *TreeFS) Rename(string, string) error { return storage.ErrReadOnly }

func (t *TreeFS) MkdirAll(string, os.FileMode) error { return storage.ErrReadOnly }

func (t *TreeFS) ReadDir(string) ([]os.DirEntry, error) { return nil, errUnsupported }

func (t *TreeFS) Walk(string, iofs.WalkDirFunc) error { return errUnsupported }

func (t *TreeFS) Getwd() (string, error) { return t.root, nil }

var _ storage.FS = (*TreeFS)(nil)

type treeFileInfo struct {
	name string
	size int64
}

func (i treeFileInfo) Name() string       { return i.name }
func (i treeFileInfo) Size() int64        { return i.size }
func (i treeFileInfo) Mode() os.FileMode  { return readOnlyMode }
func (i treeFileInfo) ModTime() time.Time { return time.Time{} }
func (i treeFileInfo) IsDir() bool        { return false }
func (i treeFileInfo) Sys() any           { return nil }
