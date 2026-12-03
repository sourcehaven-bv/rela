// Package gitclone clones a git repository that holds rela projects, and
// signs in to GitHub with the device flow. The GitHub token lives in the
// keychain the caller passes; no function returns it.
package gitclone

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/git"
	"github.com/Sourcehaven-BV/rela/internal/keychainhost"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// Keychain stores the GitHub token. Get and Delete return
// [ErrKeychainNotFound] for a missing item. An implementation must not log
// its arguments: the secret is one of them.
type Keychain interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// ErrKeychainNotFound is what a [Keychain] returns for a missing item.
var ErrKeychainNotFound = keychainhost.ErrNotFound

// The device flow ends with one of these when the user does not sign in.
var (
	ErrAccessDenied = git.ErrAccessDenied
	ErrExpiredToken = git.ErrExpiredToken
)

// ErrNoKeychain refuses an operation that needs the keychain.
var ErrNoKeychain = errors.New("gitclone: no keychain")

// ValidURL reports whether url is an HTTPS repository URL that can be
// cloned.
func ValidURL(url string) bool { return git.IsValidRepoURL(url) }

// RepoName is the folder name a clone of url gets, or "" when url names
// none.
func RepoName(url string) string { return git.ExtractRepoName(url) }

// Options says what to clone and where.
type Options struct {
	// URL is the repository; see [ValidURL].
	URL string
	// BaseDir is the folder the clone goes into. The clone is refused when
	// its folder would fall outside BaseDir.
	BaseDir string
}

// Result is a finished clone.
type Result struct {
	// Dir is the folder of the clone, inside BaseDir.
	Dir string
	// Projects are the rela projects in the clone, each inside Dir.
	Projects []string
}

// Clone clones opts.URL into a folder named after the repository inside
// opts.BaseDir. The stored GitHub token is sent only to github.com; any
// other host is cloned without it. kc may be nil, which clones without a
// token. The token is not written into the clone.
func Clone(ctx context.Context, kc Keychain, opts Options) (Result, error) {
	return clone(ctx, kc, opts, nil)
}

// clone is [Clone] with extra trusted certificates, for tests.
func clone(ctx context.Context, kc Keychain, opts Options, caBundle []byte) (Result, error) {
	if !ValidURL(opts.URL) {
		return Result{}, errors.New("invalid repository URL; use HTTPS, as in https://github.com/user/repo")
	}
	name := RepoName(opts.URL)
	if name == "" {
		return Result{}, errors.New("could not determine the repository name from the URL")
	}
	if opts.BaseDir == "" {
		return Result{}, errors.New("no clone folder chosen")
	}
	var token string
	if kc != nil && isGitHub(opts.URL) {
		var err error
		if token, err = keychainhost.GitHubToken(kc); err != nil {
			return Result{}, err
		}
	}
	dir := filepath.Join(opts.BaseDir, name)
	err := git.CloneContext(ctx, git.CloneOptions{
		URL: opts.URL, Path: dir, BaseDir: opts.BaseDir, Token: token, CABundle: caBundle,
	})
	if err != nil {
		return Result{}, err
	}
	return Result{Dir: dir, Projects: contained(dir, localproject.FindProjects(dir))}, nil
}

// isGitHub reports whether rawURL's host, without port, is github.com.
func isGitHub(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), "github.com")
}

// contained keeps the paths that lie inside dir.
func contained(dir string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// DeviceCode is a started GitHub device flow: the code the user enters at
// the verification URL.
type DeviceCode struct {
	UserCode        string
	VerificationURL string
	deviceCode      string
	interval        int
}

// StartDeviceFlow asks GitHub for a device code for the OAuth app clientID.
func StartDeviceFlow(ctx context.Context, clientID string) (DeviceCode, error) {
	resp, err := git.NewOAuth(git.OAuthConfig{ClientID: clientID}).RequestDeviceCode(ctx)
	if err != nil {
		return DeviceCode{}, err
	}
	return DeviceCode{
		UserCode:        resp.UserCode,
		VerificationURL: resp.VerificationURI,
		deviceCode:      resp.DeviceCode,
		interval:        resp.Interval,
	}, nil
}

// WaitDeviceFlow waits until the user signs in with code, then stores the
// token in kc. It ends with [ErrAccessDenied] or [ErrExpiredToken] when the
// user does not sign in.
func WaitDeviceFlow(ctx context.Context, kc Keychain, clientID string, code DeviceCode) error {
	if kc == nil {
		return ErrNoKeychain
	}
	if code.deviceCode == "" {
		return errors.New("gitclone: no device flow started")
	}
	oauth := git.NewOAuth(git.OAuthConfig{ClientID: clientID})
	tok, err := oauth.WaitForAuthorization(ctx, code.deviceCode, code.interval)
	if err != nil {
		return err
	}
	return keychainhost.SetGitHubToken(kc, tok.AccessToken)
}

// HasToken reports whether kc holds a GitHub token.
func HasToken(kc Keychain) bool {
	if kc == nil {
		return false
	}
	tok, err := keychainhost.GitHubToken(kc)
	return err == nil && tok != ""
}

// ClearToken removes the GitHub token from kc.
func ClearToken(kc Keychain) error {
	if kc == nil {
		return ErrNoKeychain
	}
	return keychainhost.ClearGitHubToken(kc)
}

// MigrateToken moves a token kept elsewhere into kc, for a caller that
// stored it in plain preferences before. An empty token does nothing.
func MigrateToken(kc Keychain, token string) error {
	if kc == nil {
		return ErrNoKeychain
	}
	if token == "" {
		return nil
	}
	return keychainhost.SetGitHubToken(kc, token)
}
