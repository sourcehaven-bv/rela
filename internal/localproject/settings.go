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

// Connection is one connections.yaml entry and the state of its token.
type Connection struct {
	Name  string
	State string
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

// KeychainSecrets lists the names of the project's keychain secrets,
// without the connector token items.
func (s *Settings) KeychainSecrets() ([]string, error) {
	fromKeychain, err := s.host.secrets.all(s.host.docID)
	return slices.Sorted(maps.Keys(withoutTokenItems(fromKeychain))), err
}

// Untrusted says the keychain secrets were stored for the project's
// document ID at another place, as after a move or copy.
func (s *Settings) Untrusted() bool {
	_, trusted, err := s.host.secrets.forPlace(s.host.docID, s.host.Path())
	return err == nil && !trusted
}

// FileSecrets lists the names of the secrets in the project's secrets
// file; none when it has no such file.
func (s *Settings) FileSecrets() ([]string, error) {
	fromFile, err := s.host.dir.Secrets("")
	if errors.Is(err, secrets.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(fromFile)), nil
}

// FileText is the stored content of the named host config file, such as
// [AIFile].
func (s *Settings) FileText(name string) string {
	return hostFileText(s.host, name)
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

// Connections lists the declared connections with their token state, or
// says why the project has none.
func (s *Settings) Connections(ctx context.Context) (rows []Connection, errMsg string) {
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
