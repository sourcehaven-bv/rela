package relaapp

import (
	"context"
	"net/http"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// Opener opens the project at a canonical path for [OpenLocal]. The host's
// composition root supplies it: it builds the project services and the
// data-entry app, which this package does not import.
type Opener interface {
	// Open opens the project at path, a folder or a .rela document. kc is
	// nil when the project was opened without [WithKeychain]. It fails
	// with [ErrInUse] when another process holds the project.
	Open(path string, kc Keychain) (Backend, error)
}

// Backend is one opened project as an [Opener] builds it. [LocalProject]
// adds the lifecycle around it: admission, draining and the network
// guard. A Backend need not be safe for concurrent Close.
type Backend interface {
	Root() string
	Opened() string
	Name() string
	NeedsSetup() bool
	Schema() uihost.SchemaSummary
	// UIConfig is the loaded data-entry.yaml; nil while the project needs
	// setup.
	UIConfig() *uiconf.Config
	Spaces(ctx context.Context) []Space
	Handler(ui uihost.Builder) http.Handler
	// StartBackground starts the background work under ctx. The returned
	// channel closes once all of it stopped.
	StartBackground(ctx context.Context) (<-chan struct{}, error)
	// RunNotifier evaluates desktop.yaml as the desktop user until ctx
	// ends.
	RunNotifier(ctx context.Context, notify func(Notice), badge func(count int)) error
	// WriteSetup closes the project and writes a generated data-entry.yaml.
	WriteSetup(ctx context.Context, appName string) error
	// Settings fails with [ErrNoKeychain] on a project opened without a
	// keychain.
	Settings(ctx context.Context) (SettingsBackend, error)
	Close() error
}

// SettingsBackend edits one project's secrets, connector tokens and AI and
// mail settings, for [Settings]. No method returns a secret or token value.
type SettingsBackend interface {
	KeychainSecrets() ([]string, error)
	Untrusted() bool
	FileSecrets() ([]string, error)
	// FileText is the stored content of the named settings file.
	FileText(name string) string
	// Connections lists the declared connections, or says why there are
	// none.
	Connections(ctx context.Context) ([]Connection, string)
	SetSecret(name, value string) error
	DeleteSecret(name string) error
	TrustSecrets() error
	SetToken(ctx context.Context, name, input string) error
	DeleteToken(ctx context.Context, name string) error
	SaveFile(ctx context.Context, name, content string) (reopen bool, err error)
}
