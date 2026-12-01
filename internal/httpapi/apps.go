package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strconv"
	"strings"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/project"
)

// appsDir is the project directory holding custom apps. Each app is a
// subdirectory containing an index.html (plus any sibling assets). Mirrors the
// actions/ and scripts/ convention: a top-level project directory read through
// the project files loader, never stored in the entity store. On a backend
// that keeps the project in a database, that database may carry it
// (FEAT-UP14BT).
//
// An app is live iff apps/<id>/index.html exists and <id> is a valid app id.
// Unpublish by renaming the folder or removing its index.html.
const appsDir = project.AppsDir

// appIndexFile is the entry document for an app directory.
const appIndexFile = "index.html"

// appSDKEntry is the reserved per-app path that serves the rela bridge SDK
// (window.rela). Apps include it with <script src="_rela.js"></script>. The
// leading underscore keeps it from colliding with a real app asset (entry names
// starting with "_" are not served from the app's own files).
const appSDKEntry = "_rela.js"

// appCSSEntry is the reserved per-app path that serves rela's optional theme
// tokens + base controls. Apps opt in with <link rel="stylesheet"
// href="_rela.css">. Reserved like _rela.js (underscore-prefixed).
const appCSSEntry = "_rela.css"

// appEditorEntry is the reserved per-app path that serves the <rela-editor>
// markdown-editor Custom Element (TKT-5F9V56). Apps opt in with
// <script src="_rela-editor.js"></script>. Separate from _rela.js so only apps
// that use the editor pay its bundle. Reserved (underscore-prefixed).
const appEditorEntry = "_rela-editor.js"

// appEditorCSSEntry is the reserved per-app path that serves the <rela-editor>
// stylesheet. A file, not an inline <style>: the app CSP has no
// 'unsafe-inline', so a runtime-injected style element would be blocked and the
// editor would render unstyled.
const appEditorCSSEntry = "_rela-editor.css"

// maxAppFileBytes caps the size of any single served app file. Generous for a
// single-page app's assets while bounding memory pressure from a pathological
// file.
const maxAppFileBytes = 4 * 1024 * 1024

// appMetaPrefix is the prefix for the <meta name="..."> tags an app uses to
// describe itself in its index.html.
const appMetaPrefix = "rela-app:"

// currentBridgeVersion is the bridge/SDK contract version this server serves.
// Every app MUST declare the contract it was written against via
// <meta name="rela-app:bridge-version" content="N">. The server rejects an app
// that asks for a NEWER bridge than it provides (clear error instead of an app
// silently calling methods that don't exist). When the bridge gets a breaking
// change, bump this and add a compatibility path keyed on the app's declared
// version (e.g. serve a version-matched _rela.js). Until then there is one
// version; the field exists so future-us has the seam.
const currentBridgeVersion = 1

// appInfo is the parsed description of an app. ID is the folder name; the rest
// comes from <meta name="rela-app:*"> tags in index.html. BridgeVersion is the
// declared rela-app:bridge-version (0 if absent/unparseable — which is invalid).
type appInfo struct {
	ID            string
	Title         string
	Label         string
	Description   string
	BridgeVersion int
}

// scanApps lists the live apps under apps/: every subdirectory with a valid
// id that contains an index.html. It reads each index.html to extract
// metadata, so the returned list is populated for the sidebar. A missing apps/
// directory yields an empty list, not an error.
func scanApps(ctx context.Context, files ProjectAssets) ([]appInfo, error) {
	ids, err := files.Dirs(ctx, appsDir)
	if err != nil {
		return nil, fmt.Errorf("cannot list %s directory", appsDir)
	}

	var apps []appInfo
	for _, id := range ids {
		if !dataentryconfig.ValidAppID(id) {
			continue
		}
		index, err := openAppEntry(ctx, files, id, appIndexFile)
		if err != nil {
			continue
		}
		info := parseAppMeta(index)
		info.ID = id
		if reason := validateBridgeVersion(info.BridgeVersion); reason != "" {
			slog.Warn("skipping app with invalid bridge version", "app", id, "version", info.BridgeVersion, "reason", reason)
			continue
		}
		apps = append(apps, info)
	}
	slices.SortFunc(apps, func(a, b appInfo) int { return cmp.Compare(a.ID, b.ID) })
	return apps, nil
}

// appExists reports whether apps/<id>/index.html exists (id pre-validated).
func appExists(ctx context.Context, files ProjectAssets, id string) bool {
	_, err := openAppEntry(ctx, files, id, appIndexFile)
	return err == nil
}

// openAppEntry reads apps/{id}/{entry} through files. entry uses forward
// slashes; "." and ".." segments and absolute paths are rejected before the
// read. Containment is the loader's: on disk each app directory is its own
// os.Root, so a symlink in one app cannot reach another app or the project.
// Returns the bytes, or an error for missing/oversize/escaping entries; the
// size is checked before reading.
func openAppEntry(ctx context.Context, files ProjectAssets, id, entry string) ([]byte, error) {
	if id == "" || !dataentryconfig.ValidAppID(id) {
		return nil, fmt.Errorf("invalid app id: %q", id)
	}
	clean := path.Clean("/" + entry)
	if clean == "/" {
		return nil, errors.New("empty entry path")
	}
	rel := strings.TrimPrefix(clean, "/")
	if !fs.ValidPath(rel) {
		return nil, fmt.Errorf("invalid entry path: %q", entry)
	}

	f, err := files.Open(ctx, path.Join(appsDir, id, rel))
	if err != nil {
		return nil, fmt.Errorf("app entry not found: %s/%s", id, rel)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("app entry not found: %s/%s", id, rel)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("app entry is a directory: %s/%s", id, rel)
	}
	if info.Size() > maxAppFileBytes {
		return nil, fmt.Errorf("app entry too large: %s/%s (max %d bytes)", id, rel, maxAppFileBytes)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxAppFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read app entry: %s/%s", id, rel)
	}
	if len(b) > maxAppFileBytes {
		return nil, fmt.Errorf("app entry too large: %s/%s (max %d bytes)", id, rel, maxAppFileBytes)
	}
	return b, nil
}

// appContentTypes maps the file extensions apps actually use to fixed
// Content-Types. We use an explicit map rather than mime.TypeByExtension so the
// type is deterministic regardless of the deploy box's OS MIME registry (which
// can both omit and, worse, override entries) — a correct type is load-bearing:
// nosniff means a .js served as the wrong type won't run under script-src.
var appContentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".wasm":  "application/wasm",
	".txt":   "text/plain; charset=utf-8",
	".map":   "application/json",
}

// AppEntryContentType returns the Content-Type for an app or custom/ entry by extension,
// from a fixed allow-map (deterministic across deploys). Unknown extensions get
// application/octet-stream — the browser won't execute or render them, which is
// the safe default under nosniff.
func AppEntryContentType(entry string) string {
	if ct, ok := appContentTypes[strings.ToLower(path.Ext(entry))]; ok {
		return ct
	}
	return "application/octet-stream"
}

// parseAppMeta extracts an app's self-description from <meta name="rela-app:*">
// tags in index.html's <head>. title/label/description are optional;
// bridge-version is required and validated separately (validateBridgeVersion).
// Parse errors yield a zero appInfo (BridgeVersion 0 → invalid).
func parseAppMeta(htmlBytes []byte) appInfo {
	var info appInfo
	doc, err := nethtml.Parse(bytes.NewReader(htmlBytes))
	// coverage-ignore-start: defensive: nethtml.Parse only errors when the reader errors, and bytes.Reader never does
	if err != nil {
		return info
	}
	// coverage-ignore-end
	head := findFirstElementByAtom(doc, atom.Head)
	if head == nil {
		return info
	}
	for c := head.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != nethtml.ElementNode || c.DataAtom != atom.Meta {
			continue
		}
		var name, content string
		for _, a := range c.Attr {
			switch a.Key {
			case "name":
				name = a.Val
			case "content":
				content = a.Val
			}
		}
		if !strings.HasPrefix(name, appMetaPrefix) {
			continue
		}
		switch strings.TrimPrefix(name, appMetaPrefix) {
		case "title":
			info.Title = content
		case "label":
			info.Label = content
		case "description":
			info.Description = content
		case "bridge-version":
			if n, err := strconv.Atoi(strings.TrimSpace(content)); err == nil {
				info.BridgeVersion = n
			}
		}
	}
	return info
}

// validateBridgeVersion checks an app's declared bridge-version against what this
// server provides. Apps must declare a version (>= 1); a missing/unparseable one
// is 0 → rejected. An app asking for a NEWER bridge than the server provides is
// rejected (it would call methods the server's SDK doesn't have). Older
// versions are allowed (forward-compatible; future bumps add a per-version
// compatibility path). Returns a user-facing reason string, or "" if OK.
func validateBridgeVersion(v int) string {
	switch {
	case v <= 0:
		return "app is missing a valid <meta name=\"rela-app:bridge-version\" content=\"N\"> (required)"
	case v > currentBridgeVersion:
		return fmt.Sprintf("app requires bridge version %d but this server provides %d (upgrade rela)", v, currentBridgeVersion)
	default:
		return ""
	}
}

// findFirstElementByAtom returns the first element node with the given atom in a
// depth-first walk, or nil.
func findFirstElementByAtom(n *nethtml.Node, a atom.Atom) *nethtml.Node {
	if n.Type == nethtml.ElementNode && n.DataAtom == a {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findFirstElementByAtom(c, a); found != nil {
			return found
		}
	}
	return nil
}

// ProjectAssets reads the operator's custom/ and apps/ files. Declared here,
// at the consumer: config.Loader plus the optional [config.Stater] and
// [config.DirLister] capabilities, which [NewApp] requires of its loader.
// Exported because [UIHost] hands it to the web UI.
type ProjectAssets interface {
	Load(ctx context.Context, name string) ([]byte, error)
	Open(ctx context.Context, name string) (fs.File, error)
	Stat(ctx context.Context, name string) (fs.FileInfo, error)
	Dirs(ctx context.Context, dir string) ([]string, error)
}
