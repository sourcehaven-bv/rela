package relaapp

import (
	"context"
	"fmt"

	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// SettingsFile names a settings file [Settings.SaveFile] may write.
type SettingsFile int

// The settings files. Both live in the project's state, not beside its
// config.
const (
	AISettings SettingsFile = iota + 1
	MailSettings
)

// name is the file name of f, or "" for an unknown file.
func (f SettingsFile) name() string {
	switch f {
	case AISettings:
		return localproject.AIFile
	case MailSettings:
		return localproject.MailFile
	}
	return ""
}

// Settings edits one project's secrets, connector tokens and AI and mail
// settings. No method returns a secret or token value. Every method
// returns [ErrClosed] once the project closed.
type Settings struct {
	l *LocalProject
	s *localproject.Settings
}

// SettingsView is what a settings screen shows: names and states, never
// secret values.
type SettingsView struct {
	Secrets          []string     `json:"secrets"`
	FileSecrets      []string     `json:"file_secrets"`
	AI               string       `json:"ai"`
	Mail             string       `json:"mail"`
	Untrusted        bool         `json:"untrusted"`
	Connections      []Connection `json:"connections"`
	ConnectionsError string       `json:"connections_error,omitempty"`
}

// Connection is one declared connection and the state of its token.
type Connection struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// Settings returns the project's settings. It fails with [ErrNoKeychain]
// on a project opened without [WithKeychain].
func (l *LocalProject) Settings(ctx context.Context) (*Settings, error) {
	release, err := l.enter()
	if err != nil {
		return nil, err
	}
	defer release()
	s, err := l.p.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return &Settings{l: l, s: s}, nil
}

// View returns the settings. The error is the first part that could not be
// read; the view holds the rest.
func (s *Settings) View(ctx context.Context) (SettingsView, error) {
	release, err := s.l.enter()
	if err != nil {
		return SettingsView{}, err
	}
	defer release()
	var out SettingsView
	var firstErr error
	if out.Secrets, err = s.s.KeychainSecrets(); err != nil {
		firstErr = err
	}
	if out.FileSecrets, err = s.s.FileSecrets(); err != nil && firstErr == nil {
		firstErr = err
	}
	out.AI = s.s.FileText(localproject.AIFile)
	out.Mail = s.s.FileText(localproject.MailFile)
	out.Untrusted = s.s.Untrusted()
	rows, connErr := s.s.Connections(ctx)
	out.ConnectionsError = connErr
	out.Connections = make([]Connection, len(rows))
	for i, c := range rows {
		out.Connections[i] = Connection{Name: c.Name, State: c.State}
	}
	return out, firstErr
}

// SetSecret stores a secret in the keychain.
func (s *Settings) SetSecret(name, value string) error {
	return s.do(func() error { return s.s.SetSecret(name, value) })
}

// DeleteSecret removes a secret from the keychain.
func (s *Settings) DeleteSecret(name string) error {
	return s.do(func() error { return s.s.DeleteSecret(name) })
}

// TrustSecrets lets the project's current place read the keychain secrets
// stored for it elsewhere, as after a move or copy. Ask the user first.
func (s *Settings) TrustSecrets() error {
	return s.do(s.s.TrustSecrets)
}

// SetToken stores a connection's token: the refresh token, or the
// provider's JSON token response.
func (s *Settings) SetToken(ctx context.Context, name, input string) error {
	return s.do(func() error { return s.s.SetToken(ctx, name, input) })
}

// DeleteToken removes a connection's token.
func (s *Settings) DeleteToken(ctx context.Context, name string) error {
	return s.do(func() error { return s.s.DeleteToken(ctx, name) })
}

// SaveFile stores a settings file after checking it parses; empty content
// removes it. reopen says the project must be opened again for the change
// to apply.
func (s *Settings) SaveFile(ctx context.Context, file SettingsFile, content string) (reopen bool, err error) {
	name := file.name()
	if name == "" {
		return false, fmt.Errorf("relaapp: unknown settings file %d", file)
	}
	err = s.do(func() error {
		reopen, err = s.s.SaveFile(ctx, name, content)
		return err
	})
	return reopen, err
}

// do runs fn unless the project closed.
func (s *Settings) do(fn func() error) error {
	release, err := s.l.enter()
	if err != nil {
		return err
	}
	defer release()
	return fn()
}
