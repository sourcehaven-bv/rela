package main

import (
	"log/slog"

	"github.com/zalando/go-keyring"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp/gitclone"
)

// osKeychain is the OS keychain: the macOS Keychain, the Windows
// Credential Manager or the Secret Service. It never logs its arguments.
type osKeychain struct{}

// Get reads an item; a missing one is [relaapp.ErrKeychainNotFound].
func (osKeychain) Get(service, user string) (string, error) { return keyring.Get(service, user) }

// Set writes an item.
func (osKeychain) Set(service, user, secret string) error { return keyring.Set(service, user, secret) }

// Delete removes an item; a missing one is [relaapp.ErrKeychainNotFound].
func (osKeychain) Delete(service, user string) error { return keyring.Delete(service, user) }

var _ relaapp.Keychain = osKeychain{}

// migrateGitHubToken moves a GitHub token kept in the preferences file by
// an older version into the keychain, and removes it from the file.
func migrateGitHubToken(prefs *Preferences, kc gitclone.Keychain) {
	if prefs.LegacyGitHubToken == "" {
		return
	}
	if err := gitclone.MigrateToken(kc, prefs.LegacyGitHubToken); err != nil {
		slog.Warn("could not move the GitHub token to the keychain", "error", err)
		return
	}
	prefs.LegacyGitHubToken = ""
	if err := prefs.Save(); err != nil {
		slog.Warn("could not save preferences", "error", err)
	}
}
