// rela-desktop runs the data entry application as a native desktop app using Wails.
//
// Usage:
//
//	rela-desktop [-project .]
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/Sourcehaven-BV/rela/internal/dataentry"
	"github.com/Sourcehaven-BV/rela/pkg/localbackend"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp/gitclone"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp/localdir"
)

// Default window geometry, used when there is no saved state.
const (
	defaultWindowWidth  = 1280
	defaultWindowHeight = 800
)

// singleInstanceID identifies this app's instance lock. It matches the bundle
// identifier in build/package/macos/Info.plist.
const singleInstanceID = "com.sourcehaven.rela-desktop"

// SingleInstanceSecret keys the IPC between a second launch and the running
// instance. Override at build time with
// -ldflags "-X main.SingleInstanceSecret=<value>".
//
// The transport is not private: on macOS it is an NSDistributedNotification,
// readable by any process in the user's session. Unencrypted, the payload
// would disclose the project path, and any local process could forge a launch
// to make rela-desktop open a directory of its choosing. Encrypting removes
// both, and costs nothing.
//
// This is deliberately a constant rather than a random per-run value: the two
// processes derive the key independently and never negotiate, so a random key
// would simply never match. It is therefore obfuscation of a local channel,
// not a secret — which is the whole threat model here.
//
//nolint:gosec // G101: hardcoded by necessity, per the paragraph above
var SingleInstanceSecret = "rela-desktop/single-instance/v1"

// singleInstanceKey derives the 32-byte key Wails expects.
func singleInstanceKey() [32]byte {
	return sha256.Sum256([]byte(SingleInstanceSecret))
}

// Version is set at build time via -ldflags.
var Version = "dev"

// GitHubClientID is the OAuth App client ID for rela-desktop.
// Users can create their own OAuth App at https://github.com/settings/developers
// For development, use a test client ID.
const GitHubClientID = "" // Set via build flags or environment

// Desktop is the backend bound to the Wails frontend.
// It manages project lifecycle: opening a directory picker, loading a project,
// and persisting recent projects in user preferences.
type Desktop struct {
	// ctx carries the desktop Principal for the life of the process. Under
	// Wails v2 this doubled as the runtime handle; v3 separates the two, so
	// this is now only an attribution context.
	ctx   context.Context  //nolint:containedctx // lives for the struct lifetime
	wails *application.App // Wails v3 runtime handle
	main  mainWindows      // the main window, found again after a close
	mu    sync.RWMutex
	// registry holds every loaded project. The single-project fields below
	// still track the active one; they are the "no project loaded" path and
	// the welcome page's view of the world.
	registry          *projectRegistry
	active            *relaapp.LocalProject // the active project; nil when none is loaded
	handler           http.Handler
	loadErr           string
	prefs             *Preferences
	cloneAuth         *gitclone.DeviceCode
	lastCloneDir      string   // tracks the most recent clone for project selection
	pendingSetupDir   string   // project awaiting data-entry.yaml setup
	pendingSetupTypes []string // entity types of the project pending setup
	pendingProject    string   // project to load once the instance lock is held
	keychain          relaapp.Keychain
	menuReady         atomic.Bool       // true once the native menu exists (post-Run)
	menu              *menuBar          // the menu bar; nil until main builds it
	settings          *ProjectSettings  // the Project Settings service; nil until main builds it
	notify            *notifyHub        // notifications and Dock badge; nil in tests
	quick             *quickEntryHotkey // the quick entry shortcut; nil until main builds it
}

// ServiceName identifies this service to the Wails v3 runtime.
func (d *Desktop) ServiceName() string { return "rela-desktop" }

// ServiceStartup is the Wails v3 replacement for v2's OnStartup. It receives
// the application-lifetime context, which is cancelled just before shutdown.
// coverage-ignore-func: Wails lifecycle callback
//
//nolint:unparam // signature is fixed by Wails' ServiceStartup interface
func (d *Desktop) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	d.ctx = ctx

	// Deferred from main so a redundant second instance never opens the store.
	// The menu is not live yet (see refreshMenu), so any refresh triggered by
	// this load is suppressed; main sets the fully-built menu straight after.
	if d.pendingProject != "" {
		// contextcheck: LoadProject takes no ctx by design — it owns the
		// project lifetime and cancels via d.stopScheduler, not the caller's
		// context. Threading ctx here would be a wider refactor.
		//nolint:contextcheck // see above
		if errMsg := d.LoadProject(d.pendingProject); errMsg != "" {
			slog.Warn("could not load project", "path", d.pendingProject, "error", errMsg)
		}
	}
	return nil
}

// ServiceShutdown releases the loaded project on quit. Wails v2 had no
// shutdown hook wired, so the scheduler and services leaked on exit.
// Note: the interface takes no context — adding one silently opts out.
// coverage-ignore-func: Wails lifecycle callback
//
//nolint:unparam // signature is fixed by Wails' ServiceShutdown interface
func (d *Desktop) ServiceShutdown() error {
	d.releaseLoadedProject()
	return nil
}

// onSecondInstanceLaunch handles another rela-desktop being started while this
// one is running. Only one instance may hold a project: the sqlite backend
// takes an exclusive lock at Open (DEC-LFSYNY), so a second process would fail
// to open the store rather than compete for it. Instead of letting that happen,
// we adopt the second instance's project and focus this window.
//
// data.Args is the second process's argv and data.WorkingDir its cwd, so a
// relative -project must be resolved against THAT directory, not ours.
// coverage-ignore-func: requires a second process
func (d *Desktop) onSecondInstanceLaunch(data application.SecondInstanceData) {
	if dir := projectDirFromArgs(data.Args, data.WorkingDir); dir != "" {
		if errMsg := d.LoadProject(dir); errMsg != "" {
			slog.Warn("second instance: could not load project", "path", dir, "error", errMsg)
		} else {
			d.reloadWindow()
		}
	}

	// Bring the main window forward regardless — the user asked for the app.
	d.showMainWindow()
}

// projectDirFromArgs extracts an absolute project directory from a second
// instance's argv. It returns "" when no project was named, so the caller
// leaves the currently-open project alone.
func projectDirFromArgs(args []string, workingDir string) string {
	val := ""
	for i := 1; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-project" || a == "--project":
			if i+1 < len(args) {
				val = args[i+1]
			}
		case strings.HasPrefix(a, "-project="):
			val = strings.TrimPrefix(a, "-project=")
		case strings.HasPrefix(a, "--project="):
			val = strings.TrimPrefix(a, "--project=")
		}
	}
	if val == "" {
		return ""
	}
	if !filepath.IsAbs(val) {
		val = filepath.Join(workingDir, val)
	}
	// "." resolves to the launching shell's cwd, which is only a project if it
	// actually looks like one; otherwise treat it as "no project named".
	if !isRelaProject(val) {
		return ""
	}
	return val
}

// onOpenedWithFile handles a .rela document or a project folder opened from
// Finder (double click, drop on the Dock icon, or "Open With"). macOS
// delivers this as an Apple Event rather than argv, so it arrives here and
// not through -project.
// coverage-ignore-func: requires Finder
func (d *Desktop) onOpenedWithFile(path string) {
	if path == "" {
		return
	}
	if !isRelaProject(path) {
		d.errorDialog("Not a rela project",
			filepath.Base(path)+" is not a .rela document and does not contain a schema.yaml or .rela directory.")
		return
	}
	if errMsg := d.LoadProject(path); errMsg != "" {
		d.errorDialog("Failed to open project", errMsg)
		return
	}
	d.reloadWindow()
	d.showMainWindow()
}

// pickDirectory shows a native directory chooser and returns the chosen path
// ("" if cancelled). Replaces v2's runtime.OpenDirectoryDialog.
// coverage-ignore-func: requires Wails runtime
func (d *Desktop) pickDirectory(title, defaultDir string) (string, error) {
	if d.wails == nil {
		return "", errors.New("application not ready")
	}
	return d.wails.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:     title,
		Directory: defaultDir, // v3's name for v2 DefaultDirectory
		// Both, because a project is either a folder or a .rela document
		// file.
		CanChooseDirectories: true,
		CanChooseFiles:       true,
	}).PromptForSingleSelection()
}

// confirmDialog asks a question in a native dialog and waits for the answer.
// Page script cannot click a native dialog, so an approval made here comes
// from the user. Cancel is the default button.
// coverage-ignore-func: requires Wails runtime
func (d *Desktop) confirmDialog(title, message, approve string) bool {
	if d.wails == nil {
		return false
	}
	answer := make(chan bool, 1)
	q := d.wails.Dialog.Question().SetTitle(title).SetMessage(message)
	q.AddButton(approve).OnClick(func() { answer <- true })
	q.AddButton("Cancel").SetAsDefault().SetAsCancel().OnClick(func() { answer <- false })
	q.Show()
	return <-answer
}

// errorDialog shows a native error dialog. Replaces v2's runtime.MessageDialog.
// coverage-ignore-func: requires Wails runtime
func (d *Desktop) errorDialog(title, message string) {
	if d.wails == nil {
		return
	}
	d.wails.Dialog.Error().SetTitle(title).SetMessage(message).Show()
}

// reloadWindow reloads the main window so it shows the active project. When
// the user closed it, a new one opens, which loads the page fresh anyway.
// coverage-ignore-func: requires Wails runtime
func (d *Desktop) reloadWindow() {
	if win := d.main.live(d.wails); win != nil {
		win.Reload()
		return
	}
	d.showMainWindow()
}

// OpenProject opens a native directory picker and loads the selected project.
// It returns an error string (empty on success) so the JS frontend can react.
// coverage-ignore-start: os-fs-event: runtime.OpenDirectoryDialog needs the live Wails runtime and a native OS
// directory picker; unreachable
// in unit tests
func (d *Desktop) OpenProject() string {
	dir, err := d.pickDirectory("Open Rela Project", "")
	if err != nil {
		return fmt.Sprintf("dialog error: %v", err)
	}
	if dir == "" {
		return "" // user cancelled
	}
	return d.LoadProject(projectRootOf(dir))
}

// coverage-ignore-end

// OpenRecentProject loads a project from the recent projects list.
// It returns an error string (empty on success) so the JS frontend can react.
func (d *Desktop) OpenRecentProject(path string) string {
	errMsg := d.LoadProject(path)
	if errMsg != "" {
		// Project no longer valid — remove from recent list.
		d.prefs.RemoveRecentProject(path)
		_ = d.prefs.Save()
		d.refreshMenu()
	}
	return errMsg
}

// failLoad records err as the current load error and returns its
// string form, so LoadProject's error branches stay one line each.
func (d *Desktop) failLoad(err error) string {
	d.mu.Lock()
	d.loadErr = err.Error()
	d.mu.Unlock()
	return err.Error()
}

// LoadProject loads a rela project from the given directory.
// releaseLoadedProject stops the scheduler and closes the services of the
// currently-loaded project, leaving no project loaded.
//
// Called BEFORE opening the next project's store, which is the ordering that
// matters. The old order (open new, close old afterwards) worked only because
// no backend held an exclusive resource: the sqlite backend takes an exclusive
// lock on the database file at Open, so re-selecting the ALREADY-OPEN project
// — an ordinary click in the recent-projects menu — would fail against this
// process's own lock, with an error naming this very pid as the culprit.
//
// Consequence worth knowing: a load that then fails leaves NO project open
// rather than the previous one. That is the honest outcome — the alternative
// is holding a store the caller believes it replaced.
func (d *Desktop) releaseLoadedProject() {
	d.mu.Lock()
	prev := d.active
	if prev != nil {
		// Drop it from the registry too, or /p/<id>/ keeps routing to a
		// handler whose store is about to close.
		d.registry.remove(projectID(prev.Opened()))
	}
	d.active = nil
	d.handler = nil
	d.mu.Unlock()
	syncQuickEntry(d)
	if prev != nil {
		_ = prev.Close()
	}
}

// LoadProject loads a project, replacing whichever project is currently open.
// Bound to the frontend, so it keeps the string-error convention.
func (d *Desktop) LoadProject(dir string) string {
	return d.loadProject(dir, false)
}

// openOptions are the options every project opens with.
func (d *Desktop) openOptions() []relaapp.LocalOption {
	if d.keychain == nil {
		return nil
	}
	return []relaapp.LocalOption{relaapp.WithKeychain(d.keychain)}
}

// loadProject opens dir. When keepExisting is set the currently-loaded project
// is left running, which is what opening a second window needs; otherwise it
// is released first: the ordering that matters, see releaseLoadedProject.
func (d *Desktop) loadProject(dir string, keepExisting bool) string {
	if !localdir.IsProject(dir) {
		if _, err := os.Stat(dir); err != nil {
			return d.failLoad(err)
		}
	}
	if !keepExisting {
		d.releaseLoadedProject()
	}
	lp, err := relaapp.OpenLocal(context.Background(), localbackend.Opener{}, dir, d.openOptions()...)
	if err != nil {
		return d.failLoad(err)
	}
	if lp.NeedsSetup() {
		d.mu.Lock()
		d.pendingSetupDir = lp.Opened()
		d.pendingSetupTypes = lp.Schema().EntityTypes
		d.loadErr = ""
		d.mu.Unlock()
		_ = lp.Close()
		return "needs_setup"
	}
	handler, err := lp.Handler(dataentry.Builder())
	if err == nil {
		err = lp.Start(context.Background())
	}
	if err != nil {
		_ = lp.Close()
		return d.failLoad(err)
	}
	opened, name := lp.Opened(), lp.Name()
	id := projectID(opened)

	d.mu.Lock()
	d.active = lp
	d.handler = handler
	d.loadErr = ""
	d.pendingSetupDir = ""
	d.pendingSetupTypes = nil
	d.mu.Unlock()
	syncQuickEntry(d)

	// Register it so /p/<id>/ can reach it, and so a later Open Project on the
	// same directory can focus this project rather than loading a second copy.
	d.registry.add(&loadedProject{id: id, root: opened, name: name, lp: lp, handler: handler})
	d.notify.startNotices(id, lp)
	if !keepExisting {
		d.main.hold(d.registry, id)
	}

	if win := d.main.live(d.wails); win != nil {
		win.SetTitle(name)
	}
	rememberRecent(d.prefs, opened, name)
	d.refreshMenu()
	return ""
}

// rememberRecent puts a successfully opened project at the top of Open
// Recent.
func rememberRecent(prefs *Preferences, path, name string) {
	prefs.AddRecentProject(path, name)
	if err := prefs.Save(); err != nil {
		slog.Warn("could not save preferences", "error", err)
	}
}

// NeedsSetup returns true if a project needs data-entry.yaml setup.
func (d *Desktop) NeedsSetup() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.pendingSetupDir != ""
}

// GetSetupInfo returns information about the project needing setup.
func (d *Desktop) GetSetupInfo() map[string]any {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.pendingSetupDir == "" {
		return map[string]any{"error": "No project pending setup"}
	}
	return map[string]any{
		"path":         d.pendingSetupDir,
		"entity_types": append([]string{}, d.pendingSetupTypes...),
	}
}

// GenerateDataEntryConfig writes a data-entry.yaml generated from the
// schema of the project pending setup, then loads it.
func (d *Desktop) GenerateDataEntryConfig(appName string) string {
	d.mu.Lock()
	dir := d.pendingSetupDir
	d.mu.Unlock()
	if dir == "" {
		return "No project pending setup"
	}
	lp, err := relaapp.OpenLocal(context.Background(), localbackend.Opener{}, dir, d.openOptions()...)
	if err != nil {
		return fmt.Sprintf("Failed to write config: %v", err)
	}
	if err := lp.WriteSetup(context.Background(), appName); err != nil {
		_ = lp.Close()
		return fmt.Sprintf("Failed to write config: %v", err)
	}
	_ = lp.Close()

	d.mu.Lock()
	d.pendingSetupDir = ""
	d.pendingSetupTypes = nil
	d.mu.Unlock()
	return d.LoadProject(dir)
}

// GetDefaultCloneDir returns the default directory for cloning repositories,
// or "" when there is no home directory to derive one from.
//
// The empty return is deliberate. Discarding the os.UserHomeDir error left
// homeDir == "" and returned the RELATIVE path "rela-projects", which
// containedPath then resolves against the process working directory — so the
// clone lands somewhere the user never chose. Containment still holds (it is a
// real base), which is what makes it easy to miss: the guard passes while the
// destination is wrong. Returning "" instead makes CloneProject refuse rather
// than guess, matching the reasoning on git.CloneOptions.BaseDir that a
// silently-relocated boundary is a different surprise, not a smaller one
// (TKT-S2SFTG).
func (d *Desktop) GetDefaultCloneDir() string {
	if d.prefs.CloneDir != "" {
		return d.prefs.CloneDir
	}
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		return ""
	}
	return filepath.Join(homeDir, "rela-projects")
}

// PickCloneDirectory opens a directory picker and returns the selected path.
// coverage-ignore-start: os-fs-event: runtime.OpenDirectoryDialog needs the live Wails runtime and a native OS
// directory picker; unreachable
// in unit tests
func (d *Desktop) PickCloneDirectory() string {
	dir, err := d.pickDirectory("Select Clone Destination", d.GetDefaultCloneDir())
	if err != nil || dir == "" {
		return ""
	}
	// Save as new default
	d.prefs.CloneDir = dir
	_ = d.prefs.Save()
	return dir
}

// coverage-ignore-end

// CloneProject clones a git repository and scans for rela projects.
// Returns a JSON response with status and any discovered projects.
func (d *Desktop) CloneProject(repoURL, baseDir string) map[string]any {
	if baseDir == "" {
		baseDir = d.GetDefaultCloneDir()
	}
	if baseDir == "" {
		return map[string]any{"error": "Could not determine a clone directory. Choose one explicitly."}
	}
	// coverage-ignore-start: os-fs-event: gitclone.Clone performs real network I/O against a remote repo
	// with no injectable transport; the success path is only reachable after an actual clone
	res, err := gitclone.Clone(context.Background(), d.keychain, gitclone.Options{URL: repoURL, BaseDir: baseDir})
	if err != nil {
		return map[string]any{"error": fmt.Sprintf("Clone failed: %v", err)}
	}

	// Cached only after Clone checked containment (TKT-S2SFTG).
	d.mu.Lock()
	d.lastCloneDir = res.Dir
	d.mu.Unlock()

	switch len(res.Projects) {
	case 0:
		return map[string]any{"status": "no_projects", "clone_dir": res.Dir}
	case 1:
		if errMsg := d.LoadProject(res.Projects[0]); errMsg != "" {
			return map[string]any{"error": errMsg}
		}
		return map[string]any{"status": "opened"}
	}
	relPaths := make([]string, len(res.Projects))
	for i, p := range res.Projects {
		rel, _ := filepath.Rel(res.Dir, p)
		if rel == "." {
			rel = "(root)"
		}
		relPaths[i] = rel
	}
	return map[string]any{"status": "multiple", "projects": relPaths, "clone_dir": res.Dir}
	// coverage-ignore-end
}

// OpenClonedProject opens a specific project from a recently cloned repository.
func (d *Desktop) OpenClonedProject(subfolder string) string {
	d.mu.RLock()
	cloneDir := d.lastCloneDir
	d.mu.RUnlock()

	if cloneDir == "" {
		return "No recent clone. Please clone a repository first."
	}

	projectDir := cloneDir
	if subfolder != "" && subfolder != "(root)" {
		projectDir = filepath.Join(cloneDir, subfolder)
	}

	return d.LoadProject(projectDir)
}

// InitRelaProject initializes a new rela project in the cloned repository.
func (d *Desktop) InitRelaProject(subfolder string) string {
	d.mu.RLock()
	cloneDir := d.lastCloneDir
	d.mu.RUnlock()

	if cloneDir == "" {
		return "No recent clone. Please clone a repository first."
	}

	projectDir := cloneDir
	if subfolder != "" {
		projectDir = filepath.Join(cloneDir, subfolder)
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			return fmt.Sprintf("Failed to create directory: %v", err)
		}
	}

	if localdir.IsProject(projectDir) {
		return "Directory is already a rela project"
	}
	if err := localdir.InitProject(projectDir); err != nil {
		return err.Error()
	}
	return d.LoadProject(projectDir)
}

// StartGitHubAuth initiates the GitHub OAuth device flow.
// Returns the user code and verification URL, or an error string.
func (d *Desktop) StartGitHubAuth() map[string]string {
	clientID := githubClientID()
	if clientID == "" {
		return map[string]string{"error": "GitHub OAuth not configured. Set RELA_GITHUB_CLIENT_ID environment variable."}
	}

	// coverage-ignore-start: os-fs-event: StartDeviceFlow makes a live HTTPS request to github.com;
	// unreachable without real network
	code, err := gitclone.StartDeviceFlow(context.Background(), clientID)
	if err != nil {
		return map[string]string{"error": fmt.Sprintf("Failed to start auth: %v", err)}
	}
	d.mu.Lock()
	d.cloneAuth = &code
	d.mu.Unlock()
	return map[string]string{"user_code": code.UserCode, "verification_url": code.VerificationURL}
	// coverage-ignore-end
}

// githubClientID is the OAuth app client ID: the build's, else
// $RELA_GITHUB_CLIENT_ID.
func githubClientID() string {
	if GitHubClientID != "" {
		return GitHubClientID
	}
	return os.Getenv("RELA_GITHUB_CLIENT_ID")
}

// CompleteGitHubAuth waits for the user to authorize and stores the token in
// the keychain. Returns empty string on success, error message on failure.
func (d *Desktop) CompleteGitHubAuth() string {
	d.mu.RLock()
	auth := d.cloneAuth
	d.mu.RUnlock()
	if auth == nil {
		return "No auth in progress. Call StartGitHubAuth first."
	}

	// coverage-ignore-start: os-fs-event: WaitDeviceFlow polls github.com until the user authorizes;
	// unreachable without real network and human interaction
	const authTimeout = 5 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), authTimeout)
	defer cancel()
	err := gitclone.WaitDeviceFlow(ctx, d.keychain, githubClientID(), *auth)
	switch {
	case errors.Is(err, gitclone.ErrAccessDenied):
		return "Authorization denied by user"
	case errors.Is(err, gitclone.ErrExpiredToken):
		return "Authorization expired. Please try again."
	case err != nil:
		return fmt.Sprintf("Authorization failed: %v", err)
	}
	d.mu.Lock()
	d.cloneAuth = nil
	d.mu.Unlock()
	return ""
	// coverage-ignore-end
}

// HasGitHubToken returns true if a GitHub token is stored.
func (d *Desktop) HasGitHubToken() bool {
	return gitclone.HasToken(d.keychain)
}

// ClearGitHubToken removes the stored GitHub token.
func (d *Desktop) ClearGitHubToken() {
	if err := gitclone.ClearToken(d.keychain); err != nil {
		slog.Warn("could not remove the GitHub token", "error", err)
	}
}

// ServeHTTP dispatches to the loaded app router or the welcome page.
func (d *Desktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	h := d.handler
	loadErr := d.loadErr
	d.mu.RUnlock()

	// The shell's own endpoints answer before any project's router, and from
	// any window: a switcher in a prefixed window still asks for the list.
	if p := r.URL.Path; p == projectsPath || strings.HasSuffix(p, projectsPath) {
		d.serveProjects(w, r)
		return
	}
	if r.URL.Path == settingsPath {
		serveSettingsPage(w)
		return
	}

	// A /p/<id>/ request names its project explicitly; anything else is served
	// by the active one, which is what the welcome page and any window opened
	// without a prefix expect.
	base := ""
	if id, rest, ok := splitProjectPath(r.URL.Path); ok {
		p := d.registry.get(id)
		if p == nil {
			// An unknown id means a stale window or a hand-typed URL. Serving
			// the welcome page is more useful than a bare 404: the project may
			// simply have been closed.
			serveWelcomePage(w, d.prefs, "That project is not open.")
			return
		}
		h = p.handler
		base = projectPrefix + id
		// Route within the project as if it were mounted at the root; the
		// project's own mux knows nothing about the prefix.
		r = r.Clone(r.Context())
		r.URL.Path = rest
	}

	if h != nil {
		// Buffer HTML so the multi-window script and base tag can be appended;
		// everything else, including SSE, streams through untouched.
		inj := &htmlInjector{ResponseWriter: w, base: base}
		h.ServeHTTP(inj, r)
		inj.finish()
		return
	}

	serveWelcomePage(w, d.prefs, loadErr)
}

// openProjectFromMenu handles File > Open Project from the native menu bar.
// coverage-ignore-func: menu callback - requires Wails runtime
func (d *Desktop) openProjectFromMenu(_ *application.Context) {
	dir, err := d.pickDirectory("Open Rela Project", "")
	if err != nil || dir == "" {
		return
	}
	root := projectRootOf(dir)

	// Already open? Bring its window forward instead of loading it twice.
	if p := d.registry.byRoot(root); p != nil {
		if errMsg := d.OpenWindow(projectPrefix+p.id+"/", p.name); errMsg != "" {
			d.errorDialog("Failed to open window", errMsg)
		}
		return
	}

	// Keep the current project running: Open Project adds a project, it does
	// not replace the one the user is looking at.
	if errMsg := d.loadProject(root, true); errMsg != "" {
		d.errorDialog("Failed to open project", errMsg)
		return
	}

	p := d.registry.byRoot(root)
	if p == nil {
		// needs_setup returns "" without registering; fall back to reloading
		// so the current window shows the setup prompt.
		d.reloadWindow()
		return
	}
	if errMsg := d.OpenWindow(projectPrefix+p.id+"/", p.name); errMsg != "" {
		d.errorDialog("Failed to open window", errMsg)
	}
}

// cloneFromGitMenu handles File > Clone from Git from the native menu bar.
// It navigates to the welcome page and triggers the clone dialog.
// coverage-ignore-func: menu callback - requires Wails runtime
func (d *Desktop) cloneFromGitMenu(_ *application.Context) {
	// Unload current project to show welcome page
	d.mu.Lock()
	d.handler = nil
	d.loadErr = ""
	d.mu.Unlock()
	// File > Show in Finder no longer has a project to show.
	d.refreshMenu()

	// Reload app to show welcome page, then emit event to show clone dialog
	d.reloadWindow()

	// Give the page time to load before emitting the event.
	// TODO(wails3): replace this sleep with a page-ready handshake.
	go func() {
		time.Sleep(100 * time.Millisecond)
		if d.wails != nil {
			d.wails.Event.Emit("show-clone-dialog")
		}
	}()
}

// showAbout displays a dialog with version and build information.
// coverage-ignore-func: menu callback - requires Wails runtime
func (d *Desktop) showAbout(_ *application.Context) {
	if d.wails == nil {
		return
	}
	d.wails.Dialog.Info().
		SetTitle("About Rela Desktop").
		SetMessage(fmt.Sprintf("Rela Desktop\nVersion %s\n\n%s/%s", Version, goruntime.GOOS, goruntime.GOARCH)).
		Show()
}

// refreshMenu rebuilds and applies the application menu.
func (d *Desktop) refreshMenu() {
	// The native menu does not exist until app.Run() has built it. Setting it
	// earlier is not merely a no-op: MenuManager.Set panics on a nil menuImpl
	// (application_darwin.go setApplicationMenu). ServiceStartup runs before
	// that point, so this must stay guarded on the post-Run flag rather than
	// on d.wails, which is assigned in main.
	if d.wails == nil || !d.menuReady.Load() {
		return
	}
	// coverage-ignore-start: os-fs-event: runtime.MenuSet/UpdateApplicationMenu need the live Wails runtime; only
	// reachable once d.ctx is a real
	// Wails context
	m := d.menu.build()
	d.wails.Menu.Set(m)
	m.Update()
	// coverage-ignore-end
}

// coverage-ignore-func: main function - entry point
// coverage-ignore-start: main-or-wiring: process entry point — flag parsing, DI wiring, and wails.Run event loop;
// exercised only at real
// process start
func main() {
	projectDir := flag.String("project", ".", "Path to the rela project directory")
	verbose := flag.Bool("verbose", false, "Verbose (debug) logging")
	quiet := flag.Bool("quiet", false, "Quiet (warn-only) logging")
	flag.Parse()

	configureLogging(*verbose, *quiet)
	// Refuses RELA_RUN_AS and applies the host command settings before any
	// project builds its export and attachment runners.
	if err := relaapp.PrepareProcess(); err != nil {
		slog.Error("refusing to start", "error", err)
		os.Exit(1)
	}

	// Fail fast if the embedded SPA is missing (BUG-W144 class regression).
	if err := dataentry.CheckEmbeddedSPA(); err != nil {
		slog.Error("embedded SPA check failed", "error", err)
		os.Exit(1)
	}

	// Load desktop preferences.
	prefs, err := loadPreferences()
	if err != nil {
		slog.Warn("could not load preferences", "error", err)
		prefs = &Preferences{}
	}

	d := &Desktop{prefs: prefs, registry: newProjectRegistry(), notify: newNotifyHub()}
	d.menu = &menuBar{d: d}
	d.keychain = osKeychain{}
	migrateGitHubToken(prefs, d.keychain)
	downloads, err := newDownloads(Downloads{
		handler: d,
		baseCtx: func() context.Context { return d.ctx },
		prompt:  func(name string) (string, error) { return promptSave(d.wails)(name) },
		alert:   d.errorDialog,
	})
	if err != nil {
		slog.Error("could not start", "error", err)
		os.Exit(1)
	}
	d.notify.notes.OnNotificationResponse(d.onNotificationClicked)
	if d.settings, err = newProjectSettings(d, d.confirmDialog); err != nil { // coverage-ignore: d is never nil here
		slog.Error("could not start", "error", err)
		os.Exit(1)
	}

	// Which project to open — resolved now, but NOT loaded yet. Opening the
	// store here would mean a redundant second instance takes the sqlite and
	// search locks before app.Run() discovers it should exit, which is the
	// contention SingleInstance exists to prevent. The load happens in
	// ServiceStartup, which only runs once this process owns the lock.
	d.pendingProject = resolveProjectDir(*projectDir, prefs)

	// The window is created before the project loads, so it opens with a
	// generic title; ServiceStartup renames it once the name is known.
	title := "Rela Desktop"

	app := application.New(application.Options{
		Name: "Rela Desktop",
		// The whole Go API + SPA is served through this one handler, exactly
		// as under v2. Verified streaming (SSE) works through it.
		Assets: application.AssetOptions{Handler: d},
		Services: append([]application.Service{application.NewService(d), application.NewService(downloads),
			application.NewService(d.settings)},
			d.notify.services()...),
		// v2 had no shutdown hook, so the scheduler and services leaked on
		// quit. ServiceShutdown now releases them.
		//
		// Quitting closes the windows without a WindowClosing event, so the
		// main window's geometry is saved here, while it still exists.
		OnShutdown: func() {
			slog.Info("shutting down")
			if win := d.main.live(d.wails); win != nil {
				saveWindowState(d.prefs, win)
			}
		},
		// Lets Finder hand .rela bundles to this app; see onOpenedWithFile.
		FileAssociations: []string{".rela"},
		// One instance only: see onSecondInstanceLaunch.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               singleInstanceID,
			EncryptionKey:          singleInstanceKey(),
			OnSecondInstanceLaunch: d.onSecondInstanceLaunch,
		},
	})
	d.wails = app
	d.quick = newQuickEntryHotkey(app, d)
	syncQuickEntry(d)

	d.newMainWindow(title)
	registerContextMenus(d.wails, d.OpenWindow)

	// Finder handing us a .rela bundle. Registered before Run so a cold launch
	// (where the event arrives during startup) is not missed.
	app.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile,
		func(e *application.ApplicationEvent) {
			d.onOpenedWithFile(e.Context().Filename())
		})

	// A click on the Dock icon with every window closed opens a new one.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, d.onDockReopen)

	// Wails calls this on the main thread while initializing, which is the
	// only context where the native menu can be built. Any refreshMenu before
	// this point is suppressed by menuReady; the ServiceStartup load happens
	// first, so the menu built here already reflects it.
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		d.menuReady.Store(true)
		d.refreshMenu()
	})

	app.Menu.Set(d.menu.build())

	if err := app.Run(); err != nil {
		slog.Error("wails error", "error", err)
		os.Exit(1)
	}
}

// coverage-ignore-end

// configureLogging sets the default slog logger based on verbose/quiet flags.
func configureLogging(verbose, quiet bool) {
	level := slog.LevelInfo
	switch {
	case verbose:
		level = slog.LevelDebug
	case quiet:
		level = slog.LevelWarn
	}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
}

// resolveProjectDir determines which project directory to load at startup.
// Priority: explicit -project flag > current dir if rela project > last project from preferences.
func resolveProjectDir(flagValue string, prefs *Preferences) string {
	// Explicit flag or current directory is a rela project.
	if flagValue != "." || isRelaProject(flagValue) {
		return flagValue
	}
	// Fall back to last project from preferences.
	if prefs.LastProject != "" && isRelaProject(prefs.LastProject) {
		return prefs.LastProject
	}
	return ""
}

// projectRootOf normalises a picked path to a project root. The open panel
// accepts files as well as directories (a .rela bundle is a package, so it is
// classified as a file), which means the selection can be an ordinary file
// inside a project — pointing at its parent is what the user meant.
// A path that is already a project, or is nothing recognizable, is returned
// unchanged so LoadProject reports the real error.
func projectRootOf(path string) string {
	if isRelaProject(path) {
		return path
	}
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		if parent := filepath.Dir(path); isRelaProject(parent) {
			return parent
		}
	}
	return path
}

// isRelaProject checks if path is a rela project folder or document.
func isRelaProject(path string) bool { return localdir.IsProject(path) }
