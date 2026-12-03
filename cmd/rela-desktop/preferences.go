package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	// appDir is the directory name within the user's config directory.
	appDir = "rela-desktop"
	// preferencesFile is the filename for stored preferences.
	preferencesFile = "preferences.json"
	// maxRecentProjects is the maximum number of recent projects to keep.
	maxRecentProjects = 10

	// minWindowDimension rejects degenerate saved geometry (a window collapsed
	// to a sliver, or a zero value from an older preferences file) that would
	// otherwise restore as an unusable window.
	minWindowDimension = 200
)

// RecentProject records a recently opened project.
type RecentProject struct {
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	LastOpened time.Time `json:"last_opened"`
}

// WindowState records the main window's geometry between runs. A zero value
// means "no saved state" and the caller should fall back to its default size;
// Valid reports that distinction so callers need not repeat the check.
type WindowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Maximized bool `json:"maximized,omitempty"`
}

// Valid reports whether the state holds usable dimensions. Position is not
// checked: a window may legitimately sit at 0,0, and an off-screen position
// is corrected by the window manager rather than by us.
func (w WindowState) Valid() bool {
	return w.Width >= minWindowDimension && w.Height >= minWindowDimension
}

// Preferences stores desktop application preferences.
type Preferences struct {
	LastProject    string          `json:"last_project,omitempty"`
	RecentProjects []RecentProject `json:"recent_projects"`
	// LegacyGitHubToken is where versions before the keychain kept the
	// GitHub token. It is only read, to move the token into the keychain.
	LegacyGitHubToken string      `json:"github_token,omitempty"`
	CloneDir          string      `json:"clone_dir,omitempty"` // default directory for cloning
	Window            WindowState `json:"window,omitzero"`
}

// prefsFileMode keeps the preferences readable by the user only: older
// versions kept the GitHub token in them.
const prefsFileMode = 0o600

// loadPreferences reads preferences from the user's config directory.
// It returns empty preferences (not an error) if the file does not exist.
// It narrows an existing file to [prefsFileMode].
func loadPreferences() (*Preferences, error) {
	path, err := preferencesPath()
	if err != nil {
		return &Preferences{}, nil //nolint:nilerr // no config dir is not an error
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if errors.Is(readErr, fs.ErrNotExist) {
			return &Preferences{}, nil
		}
		return nil, readErr
	}
	if chmodErr := os.Chmod(path, prefsFileMode); chmodErr != nil {
		return nil, chmodErr
	}

	var prefs Preferences
	if unmarshalErr := json.Unmarshal(data, &prefs); unmarshalErr != nil {
		return &Preferences{}, nil //nolint:nilerr // corrupted prefs file is not fatal
	}
	return &prefs, nil
}

// Save writes preferences to the user's config directory.
func (p *Preferences) Save() error {
	path, err := preferencesPath()
	if err != nil {
		return err
	}

	mkdirErr := os.MkdirAll(filepath.Dir(path), 0o755)
	if mkdirErr != nil {
		return mkdirErr
	}

	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, prefsFileMode); err != nil {
		return err
	}
	return os.Chmod(path, prefsFileMode)
}

// AddRecentProject adds or updates a project in the recent list and sets it as
// the last opened project. The entry is moved to the front of the list.
// The list is capped at maxRecentProjects entries.
func (p *Preferences) AddRecentProject(path, name string) {
	p.LastProject = path

	filtered := make([]RecentProject, 0, len(p.RecentProjects))
	for _, rp := range p.RecentProjects {
		if rp.Path != path {
			filtered = append(filtered, rp)
		}
	}

	entry := RecentProject{
		Path:       path,
		Name:       name,
		LastOpened: time.Now(),
	}
	p.RecentProjects = append([]RecentProject{entry}, filtered...)

	if len(p.RecentProjects) > maxRecentProjects {
		p.RecentProjects = p.RecentProjects[:maxRecentProjects]
	}
}

// RemoveRecentProject removes a project from the recent list.
// If the removed project was the last opened, LastProject is cleared.
func (p *Preferences) RemoveRecentProject(path string) {
	filtered := make([]RecentProject, 0, len(p.RecentProjects))
	for _, rp := range p.RecentProjects {
		if rp.Path != path {
			filtered = append(filtered, rp)
		}
	}
	p.RecentProjects = filtered

	if p.LastProject == path {
		p.LastProject = ""
	}
}

// ClearRecentProjects removes all recent projects and clears the last project.
func (p *Preferences) ClearRecentProjects() {
	p.RecentProjects = nil
	p.LastProject = ""
}

// preferencesPath returns the full path to the preferences file.
func preferencesPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, appDir, preferencesFile), nil
}
