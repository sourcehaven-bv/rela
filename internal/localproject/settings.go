package localproject

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/ai"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/hostconfig"
	"github.com/Sourcehaven-BV/rela/internal/mail"
	"github.com/Sourcehaven-BV/rela/internal/secrets"
	"github.com/Sourcehaven-BV/rela/internal/tokenstore"
)

// The host config files the settings edit.
const (
	AIFile   = hostconfig.AIFile
	MailFile = hostconfig.MailFile
)

// ErrNoKeychain refuses settings on a project opened without a keychain.
var ErrNoKeychain = errors.New("the keychain is not available")

// Settings edits one project's secrets (in the keychain) and its AI and
// mail settings (in the project's state). No method returns a secret or
// token value.
type Settings struct {
	host *desktopHost
	// tokens manages the project's connector tokens; nil with tokensErr
	// saying why when it has none.
	tokens    *tokenstore.Broker
	tokensErr error
}

// View is what the settings window shows: names and states, never values.
// It is the wire shape of relaapp.SettingsView.
type View struct {
	Secrets          []string     `json:"secrets"`
	FileSecrets      []string     `json:"file_secrets"`
	AI               string       `json:"ai"`
	Mail             string       `json:"mail"`
	Untrusted        bool         `json:"untrusted"`
	Connections      []Connection `json:"connections"`
	ConnectionsError string       `json:"connections_error,omitempty"`
}

// Connection is one connections.yaml entry and the state of its token.
type Connection struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// Settings returns the settings of the project.
func (p *Project) Settings(ctx context.Context) (*Settings, error) {
	if p.secrets == nil {
		return nil, ErrNoKeychain
	}
	host, err := newDesktopHost(ctx, p.paths.CacheDir, p.svc.State(), p.secrets)
	if err != nil {
		return nil, err
	}
	s := &Settings{host: host}
	s.tokens, s.tokensErr = appbuild.Tokens(p.svc)
	return s, nil
}

// View returns the project's settings. The error is the first part that
// could not be read; the view holds the rest.
func (s *Settings) View(ctx context.Context) (View, error) {
	host := s.host
	var view View
	var firstErr error
	fromKeychain, err := host.secrets.all(host.docID)
	if err != nil {
		firstErr = err
	}
	view.Secrets = slices.Sorted(maps.Keys(withoutTokenItems(fromKeychain)))
	view.Connections, view.ConnectionsError = s.connectionRows(ctx)
	if _, trusted, err := host.secrets.forPlace(host.docID, host.Path()); err == nil {
		view.Untrusted = !trusted
	}
	if fromFile, err := host.dir.Secrets(""); err == nil {
		view.FileSecrets = slices.Sorted(maps.Keys(fromFile))
	} else if !errors.Is(err, secrets.ErrNotFound) && firstErr == nil {
		firstErr = err
	}
	view.AI = hostFileText(host, hostconfig.AIFile)
	view.Mail = hostFileText(host, hostconfig.MailFile)
	return view, firstErr
}

// SetSecret stores a secret in the keychain.
func (s *Settings) SetSecret(name, value string) error {
	return s.host.secrets.set(s.host.docID, s.host.Path(), strings.TrimSpace(name), value)
}

// DeleteSecret removes a secret from the keychain.
func (s *Settings) DeleteSecret(name string) error {
	return s.host.secrets.remove(s.host.docID, s.host.Path(), name)
}

// TrustSecrets lets this place read the keychain secrets stored for the
// project's document ID. The caller asks the user first.
func (s *Settings) TrustSecrets() error {
	return s.host.secrets.trust(s.host.docID, s.host.Path())
}

// connectionRows lists the declared connections with their token state.
func (s *Settings) connectionRows(ctx context.Context) (rows []Connection, errMsg string) {
	if s.tokens == nil {
		return nil, errText(s.tokensErr)
	}
	names := slices.Sorted(maps.Keys(s.tokens.Connections()))
	rows = make([]Connection, 0, len(names))
	for _, n := range names {
		st, err := s.tokens.Status(ctx, string(n))
		row := Connection{Name: string(n)}
		switch {
		case err != nil:
			row.State = err.Error()
		case st.Err != nil:
			row.State = "Cannot read the token: " + st.Err.Error()
		case !st.Stored:
			row.State = "No token"
		case !st.NeedsConsentAt.IsZero():
			row.State = "Needs consent: run the consent flow and paste the new token"
		default:
			row.State = "Connected"
		}
		rows = append(rows, row)
	}
	return rows, ""
}

// SetToken stores a connection's token: the refresh token, or the
// provider's JSON token response, as `rela token set` reads it.
func (s *Settings) SetToken(ctx context.Context, name, input string) error {
	if s.tokens == nil {
		return s.tokensErr
	}
	tok, err := tokenstore.ParseInput([]byte(input), time.Now())
	if err != nil {
		return err
	}
	return s.tokens.Set(ctx, name, tok)
}

// DeleteToken removes a connection's token.
func (s *Settings) DeleteToken(ctx context.Context, name string) error {
	if s.tokens == nil {
		return s.tokensErr
	}
	return s.tokens.Delete(ctx, name)
}

// SaveFile stores ai.yaml or mail.yaml in the project's state after checking
// it parses; empty content removes it. reopen is set for mail.yaml, because
// the mail sender is built once when the project opens.
func (s *Settings) SaveFile(ctx context.Context, name, content string) (reopen bool, err error) {
	if nameErr := hostconfig.CheckName(name); nameErr != nil {
		return false, nameErr
	}
	key := hostFileKeyPrefix + name
	if strings.TrimSpace(content) == "" {
		err = s.host.kv.Delete(ctx, key)
	} else if err = checkHostFile(name, []byte(content)); err == nil {
		err = s.host.kv.Put(ctx, key, []byte(content))
	}
	if err != nil {
		return false, err
	}
	return name == hostconfig.MailFile, nil
}

// checkHostFile parses content as the named file would be parsed on use.
// ai.yaml is decoded strictly, so a key typed in as api_key is refused
// rather than stored in the document, where it would travel with the file.
func checkHostFile(name string, content []byte) error {
	if name == hostconfig.AIFile {
		dec := yaml.NewDecoder(bytes.NewReader(content))
		dec.KnownFields(true)
		var cfg ai.Config
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("%s: %w (put the API key in the secret %s)", name, err, ai.SecretKey)
		}
		_, err := ai.ParseConfig(content, name)
		return err
	}
	_, err := mail.ParseConfig(content, name)
	return err
}

// hostFileText returns a host config file's content, or "" when absent or
// unreadable.
func hostFileText(host *desktopHost, name string) string {
	data, err := host.File(name)
	if err != nil {
		return ""
	}
	return string(data)
}

// errText is err's message, or "" for nil.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
