package localproject

import (
	"errors"
	"strings"
)

// githubTokenUser is the keychain user of the GitHub token. Document IDs
// are hex, so it cannot collide with a project's items.
const githubTokenUser = "github-token"

// GitHubToken returns the stored GitHub token, or "" when there is none.
func GitHubToken(kc Keychain) (string, error) {
	tok, err := kc.Get(keychainService, githubTokenUser)
	if errors.Is(err, ErrKeychainNotFound) {
		return "", nil
	}
	return tok, err
}

// SetGitHubToken stores the GitHub token; an empty token removes it.
func SetGitHubToken(kc Keychain, token string) error {
	if strings.TrimSpace(token) == "" {
		return ClearGitHubToken(kc)
	}
	return kc.Set(keychainService, githubTokenUser, token)
}

// ClearGitHubToken removes the GitHub token; a missing token is no error.
func ClearGitHubToken(kc Keychain) error {
	if err := kc.Delete(keychainService, githubTokenUser); err != nil && !errors.Is(err, ErrKeychainNotFound) {
		return err
	}
	return nil
}
