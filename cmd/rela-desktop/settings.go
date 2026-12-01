package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

// settingsPath is the route of the project settings window.
const settingsPath = "/_desktop/settings"

// settingsView is what the settings window shows. It carries secret NAMES
// only: a value goes into the keychain and never comes back to a page.
type settingsView struct {
	Project     string   `json:"project"`
	Secrets     []string `json:"secrets"`
	FileSecrets []string `json:"fileSecrets"`
	AI          string   `json:"ai"`
	Mail        string   `json:"mail"`
	// Untrusted is set when the keychain holds secrets for this document's
	// ID that this place may not read yet.
	Untrusted bool `json:"untrusted"`
	// Connections lists the connections.yaml entries and whether each has
	// a token. Token values never come back to a page either.
	Connections []connectionView `json:"connections"`
	// ConnectionsError says why the project has no token store, when it
	// declares connections but cannot keep tokens.
	ConnectionsError string `json:"connectionsError,omitempty"`
	Error            string `json:"error,omitempty"`
}

// connectionView is one row of the Connections section.
type connectionView struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// ProjectSettings is the bound service behind the settings window. It edits
// one project's secrets (in the keychain) and its AI and mail settings (in
// the project's state).
//
// Every page can call a bound service, including a document's own
// custom.js. So the project a call edits is never taken from the page: Go
// pins it to the settings window when it opens one (see open), and a call
// from any other window is refused. Approving secrets also goes through
// confirm, which page script cannot answer.
type ProjectSettings struct {
	d *Desktop
	// windows maps each open settings window to its project.
	//
	// Nil: rejected by newProjectSettings.
	windows *settingsWindows
	// confirm asks the user to approve message in a native dialog and
	// reports the answer.
	//
	// Nil: accepted — every approval is refused.
	confirm func(title, message, approve string) bool
}

// newProjectSettings returns the settings service for d.
func newProjectSettings(d *Desktop, confirm func(title, message, approve string) bool) (*ProjectSettings, error) {
	if d == nil {
		return nil, errors.New("project settings: nil desktop")
	}
	return &ProjectSettings{d: d, windows: &settingsWindows{byName: map[string]string{}}, confirm: confirm}, nil
}

// settingsWindows maps a settings window's name to the id of the project it
// edits.
type settingsWindows struct {
	mu     sync.Mutex
	byName map[string]string
}

func (w *settingsWindows) add(name, projectID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.byName[name] = projectID
}

func (w *settingsWindows) remove(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.byName, name)
}

func (w *settingsWindows) project(name string) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	id, ok := w.byName[name]
	return id, ok
}

// callerWindow is the name of the window a bound call came from, or "".
func callerWindow(ctx context.Context) string {
	if w, ok := ctx.Value(application.WindowKey).(interface{ Name() string }); ok && w != nil {
		return w.Name()
	}
	return ""
}

// errNoProject is returned when no project is open.
var errNoProject = errors.New("open a project first")

// errNotSettingsWindow refuses a call from a window that is not a settings
// window.
var errNotSettingsWindow = errors.New("settings can only be changed from the Project Settings window")

// open opens a settings window for the project with this id; "" means
// the active project. It returns an error message, or "".
// coverage-ignore-func: requires Wails runtime
func (s *ProjectSettings) open(id string) string {
	d := s.d
	if d.wails == nil {
		return "application not ready"
	}
	if id == "" {
		d.mu.RLock()
		active := d.active
		d.mu.RUnlock()
		if active == nil {
			return errNoProject.Error()
		}
		id = projectID(active.Opened())
	}
	name := fmt.Sprintf("settings-%d", windowSeq.Add(1))
	s.windows.add(name, id)
	application.InvokeAsync(func() {
		win := d.wails.Window.NewWithOptions(application.WebviewWindowOptions{
			Name:   name,
			Title:  "Project Settings",
			URL:    settingsPath,
			Width:  defaultSecondaryWidth,
			Height: defaultSecondaryHeight,
			Mac:    macWindow(),
		})
		win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { s.windows.remove(name) })
		d.menu.trackWindow(win, id)
		win.Show()
	})
	return ""
}

// settingsSource is the part of a project the settings use.
type settingsSource interface {
	Settings(ctx context.Context) (*relaapp.Settings, error)
	Name() string
	Opened() string
}

// settingsTarget is the project a settings call edits.
type settingsTarget struct {
	settings *relaapp.Settings
	name     string
	opened   string
	// active is set when the project is the one at the bare root, the only
	// one SaveFile can reopen.
	active bool
}

// target resolves the project pinned to the calling window.
func (s *ProjectSettings) target(ctx context.Context) (settingsTarget, error) {
	name := callerWindow(ctx)
	if name == "" || s.windows == nil {
		return settingsTarget{}, errNotSettingsWindow
	}
	id, ok := s.windows.project(name)
	if !ok {
		return settingsTarget{}, errNotSettingsWindow
	}
	d := s.d
	p := d.registry.get(id)
	if p == nil || p.lp == nil {
		return settingsTarget{}, errors.New("that project is no longer open")
	}
	d.mu.RLock()
	active := d.active == p.lp
	d.mu.RUnlock()
	return s.targetOf(ctx, p.lp, active)
}

// targetOf opens the settings of src.
func (s *ProjectSettings) targetOf(ctx context.Context, src settingsSource, active bool) (settingsTarget, error) {
	settings, err := src.Settings(ctx)
	if err != nil {
		return settingsTarget{}, err
	}
	return settingsTarget{settings: settings, name: src.Name(), opened: src.Opened(), active: active}, nil
}

// Load returns a project's settings.
func (s *ProjectSettings) Load(ctx context.Context) settingsView {
	t, err := s.target(ctx)
	if err != nil {
		return settingsView{Error: err.Error()}
	}
	v, err := t.settings.View(ctx)
	view := settingsView{
		Project: t.name, Secrets: v.Secrets, FileSecrets: v.FileSecrets, AI: v.AI, Mail: v.Mail,
		Untrusted: v.Untrusted, ConnectionsError: v.ConnectionsError, Error: errText(err),
		Connections: make([]connectionView, len(v.Connections)),
	}
	for i, c := range v.Connections {
		view.Connections[i] = connectionView{Name: c.Name, State: c.State}
	}
	return view
}

// SetSecret stores a secret in the keychain. It returns "" or an error message.
func (s *ProjectSettings) SetSecret(ctx context.Context, name, value string) string {
	t, err := s.target(ctx)
	if err == nil {
		err = t.settings.SetSecret(ctx, name, value)
	}
	return errText(err)
}

// SetToken stores a connection's token: the refresh token, or the
// provider's JSON token response, as `rela token set` reads it. It returns
// "" or an error message.
func (s *ProjectSettings) SetToken(ctx context.Context, name, input string) string {
	t, err := s.target(ctx)
	if err == nil {
		err = t.settings.SetToken(ctx, name, input)
	}
	return errText(err)
}

// DeleteToken removes a connection's token. It returns "" or an error
// message.
func (s *ProjectSettings) DeleteToken(ctx context.Context, name string) string {
	t, err := s.target(ctx)
	if err == nil {
		err = t.settings.DeleteToken(ctx, name)
	}
	return errText(err)
}

// errTrustDeclined is returned when the user does not approve.
var errTrustDeclined = errors.New("not allowed")

// TrustSecrets lets a project's scripts read the keychain secrets stored for
// its document ID, once the user approves in a native dialog. It returns ""
// or an error message.
func (s *ProjectSettings) TrustSecrets(ctx context.Context) string {
	t, err := s.target(ctx)
	if err != nil {
		return err.Error()
	}
	msg := fmt.Sprintf("Allow %q to use the secrets stored for this document?\n\n"+
		"Only allow a document you moved or copied yourself. A document from "+
		"someone else can carry the same ID, and its scripts would then read "+
		"your secrets.", t.name)
	if s.confirm == nil || !s.confirm("Allow Secrets", msg, "Allow") {
		return errTrustDeclined.Error()
	}
	return errText(t.settings.TrustSecrets(ctx))
}

// DeleteSecret removes a secret from the keychain. It returns "" or an
// error message.
func (s *ProjectSettings) DeleteSecret(ctx context.Context, name string) string {
	t, err := s.target(ctx)
	if err == nil {
		err = t.settings.DeleteSecret(ctx, name)
	}
	return errText(err)
}

// settingsFiles are the files the settings page may save, by name.
var settingsFiles = map[string]relaapp.SettingsFile{
	"ai.yaml":   relaapp.AISettings,
	"mail.yaml": relaapp.MailSettings,
}

// SaveFile stores ai.yaml or mail.yaml in the project's state after checking
// it parses; empty content removes it. Saving mail settings reopens the
// project, because its mail sender is built once when the project opens.
// It returns "" or an error message.
func (s *ProjectSettings) SaveFile(ctx context.Context, name, content string) string {
	t, err := s.target(ctx)
	if err != nil {
		return err.Error()
	}
	file, ok := settingsFiles[name]
	if !ok {
		return fmt.Sprintf("%q is not a settings file", name)
	}
	reopen, err := t.settings.SaveFile(ctx, file, content)
	if err != nil {
		return err.Error()
	}
	if !reopen {
		return ""
	}
	if !t.active {
		return "Saved. Reopen the project to use the new mail settings."
	}
	//nolint:contextcheck // the reopened project outlives this call, so it must not inherit its context
	if msg := s.d.loadProject(t.opened, false); msg != "" && msg != "needs_setup" {
		return "Saved, but reopening the project failed: " + msg
	}
	return ""
}

// errText is err's message, or "" for nil.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// serveSettingsPage writes the settings window. A static page: it reads
// everything through the ProjectSettings service.
func serveSettingsPage(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(settingsPage))
}

const settingsPage = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Project Settings</title>
<style>
  :root { color-scheme: light dark; font: 13px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; }
  body { margin: 0; padding: 28px 24px 24px; }
  h1 { font-size: 18px; margin: 0 0 4px; }
  h2 { font-size: 14px; margin: 24px 0 6px; }
  p.hint { color: GrayText; margin: 0 0 8px; }
  table { border-collapse: collapse; width: 100%; }
  td { padding: 4px 0; border-bottom: 1px solid color-mix(in srgb, CanvasText 12%, transparent); }
  td.actions { text-align: right; }
  input, textarea, button { font: inherit; }
  input[type=text], input[type=password] { width: 100%; box-sizing: border-box; }
  textarea { width: 100%; box-sizing: border-box; min-height: 110px; font-family: ui-monospace, Menlo, monospace; }
  .row { display: flex; gap: 8px; margin-top: 8px; }
  .row > * { flex: 1; }
  .row > button { flex: none; }
  [hidden] { display: none !important; }
  #status { min-height: 1.4em; margin-top: 12px; }
  #status.error { color: #c0392b; }
</style>
</head>
<body>
<h1>Project Settings</h1>
<p class="hint" id="project"></p>

<h2>Secrets</h2>
<p class="hint">Stored in this computer's keychain, not in the project. Scripts read them with rela.secret().</p>
<div id="untrusted" hidden>
  <p>This document's scripts cannot read the secrets below yet. They were stored for a document with the
  same ID at another location. If you did not copy or move this document yourself, it may come from
  someone else, and its scripts would read your secrets.</p>
  <div class="row"><span></span><button id="trust">Allow This Document to Use Them</button></div>
</div>
<table id="secrets"></table>
<p class="hint" id="file-secrets"></p>
<form id="add-secret" class="row">
  <input type="text" id="secret-name" placeholder="Name" autocomplete="off" spellcheck="false">
  <input type="password" id="secret-value" placeholder="Value" autocomplete="off">
  <button type="submit">Save Secret</button>
</form>

<h2>Connections</h2>
<p class="hint">OAuth connections from connections.yaml. Paste the refresh token the consent flow printed,
or its whole JSON token response. Stored in the keychain; scripts get only short-lived access tokens.</p>
<p class="hint" id="connections-error"></p>
<table id="connections"></table>
<form id="add-token" class="row">
  <select id="token-name"></select>
  <input type="password" id="token-value" placeholder="Refresh token or JSON" autocomplete="off">
  <button type="submit">Save Token</button>
</form>

<h2>AI</h2>
<p class="hint">ai.yaml: provider, base_url, model. Put the API key in a secret named ai_api_key.</p>
<textarea id="ai" spellcheck="false"></textarea>
<div class="row"><span></span><button id="save-ai">Save AI Settings</button></div>

<h2>Mail</h2>
<p class="hint">mail.yaml. Put the SMTP password in a secret named smtp_password. Saving reopens the project.</p>
<textarea id="mail" spellcheck="false"></textarea>
<div class="row"><span></span><button id="save-mail">Save Mail Settings</button></div>

<div id="status"></div>

<script type="module">
import "/wails/runtime.js";

const call = (method, ...args) => window.wails.Call.ByName("main.ProjectSettings." + method, ...args);
const $ = (id) => document.getElementById(id);

function status(message, isError) {
  $("status").textContent = message || "";
  $("status").className = isError ? "error" : "";
}

async function load() {
  const view = await call("Load");
  $("project").textContent = view.project ? "For " + view.project + "." : "";
  const table = $("secrets");
  table.replaceChildren();
  for (const name of view.secrets || []) {
    const row = table.insertRow();
    row.insertCell().textContent = name;
    const actions = row.insertCell();
    actions.className = "actions";
    if (view.untrusted) continue; // removing is refused until allowed
    const remove = document.createElement("button");
    remove.textContent = "Remove";
    remove.onclick = async () => done(await call("DeleteSecret", name), "Removed " + name + ".");
    actions.append(remove);
  }
  if (!(view.secrets || []).length) table.insertRow().insertCell().textContent = "No secrets in the keychain.";
  const fromFile = view.fileSecrets || [];
  $("file-secrets").textContent = fromFile.length
    ? "Also read from .rela/secrets.yaml: " + fromFile.join(", ") + ". A keychain secret with the same name wins."
    : "";
  $("untrusted").hidden = !view.untrusted;
  const conns = $("connections");
  conns.replaceChildren();
  const select = $("token-name");
  select.replaceChildren();
  for (const c of view.connections || []) {
    const row = conns.insertRow();
    row.insertCell().textContent = c.name;
    row.insertCell().textContent = c.state;
    const actions = row.insertCell();
    actions.className = "actions";
    const remove = document.createElement("button");
    remove.textContent = "Remove Token";
    remove.onclick = async () => done(await call("DeleteToken", c.name), "Removed the token for " + c.name + ".");
    actions.append(remove);
    select.append(new Option(c.name, c.name));
  }
  if (!(view.connections || []).length) conns.insertRow().insertCell().textContent = "No connections declared.";
  $("connections-error").textContent = view.connectionsError || "";
  $("add-token").hidden = !(view.connections || []).length;
  $("ai").value = view.ai || "";
  $("mail").value = view.mail || "";
  if (view.error) status(view.error, true);
}

async function done(err, message) {
  if (err) { status(err, true); return; }
  status(message, false);
  await load();
}

$("trust").onclick = async () => done(await call("TrustSecrets"), "This document can use the secrets now.");

$("add-secret").onsubmit = async (event) => {
  event.preventDefault();
  const name = $("secret-name").value.trim();
  const err = await call("SetSecret", name, $("secret-value").value);
  if (!err) { $("secret-name").value = ""; $("secret-value").value = ""; }
  await done(err, "Saved " + name + ".");
};
$("add-token").onsubmit = async (event) => {
  event.preventDefault();
  const name = $("token-name").value;
  const err = await call("SetToken", name, $("token-value").value);
  if (!err) $("token-value").value = "";
  await done(err, "Saved the token for " + name + ".");
};
$("save-ai").onclick = async () => done(await call("SaveFile", "ai.yaml", $("ai").value), "Saved AI settings.");
$("save-mail").onclick = async () => done(await call("SaveFile", "mail.yaml", $("mail").value), "Saved mail settings.");

load().catch((err) => status(String(err), true));
</script>
</body>
</html>
`
