// Package relaapp opens a rela project for one local user, as a desktop
// app does. A [LocalProject] serves the data-entry API to an in-process UI
// host, runs the project's background work and evaluates its desktop
// notifications. It never serves a network listener: its handler refuses a
// request that arrives through a net/http server.
//
// Requests run as the desktop user: $RELA_DATAENTRY_USER when set, else
// the system user. Commands run ungated, because the host is the user's
// own machine. The project's acl.yaml, if any, still applies to that user,
// and notices are row-gated for that user. Secrets live in the OS keychain.
// The networked host is pkg/relaserver.
package relaapp

import (
	"errors"
	"os"
	"sync"
	"sync/atomic"

	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/keychainhost"
	"github.com/Sourcehaven-BV/rela/internal/localproject"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

var (
	// ErrClosed is returned by every operation on a closed project, and on
	// a project whose setup was written.
	ErrClosed = errors.New("relaapp: project closed")
	// ErrNeedsSetup is returned by operations that need data-entry.yaml
	// while the project has none; see [LocalProject.WriteSetup].
	ErrNeedsSetup = errors.New("relaapp: project needs setup")
	// ErrNotPrepared is returned by [OpenLocal] before [PrepareProcess] ran.
	ErrNotPrepared = errors.New("relaapp: PrepareProcess did not run")
	// ErrNoKeychain is returned by [LocalProject.Settings] on a project
	// opened without [WithKeychain].
	ErrNoKeychain = keychainhost.ErrNoKeychain
	// ErrInUse is returned when another window or process holds the
	// project's database.
	ErrInUse = localproject.ErrInUse
	// ErrKeychainNotFound is what a [Keychain] returns for a missing item.
	ErrKeychainNotFound = keychainhost.ErrNotFound
	// ErrDrainTimeout is returned by [LocalProject.Close] and
	// [LocalProject.WriteSetup] when requests are still running after the
	// drain timeout. The project is then left open rather than closed
	// under them.
	ErrDrainTimeout = errors.New("relaapp: requests still running")
)

// Keychain stores the project's secrets and connector tokens. rela picks
// every service and user name. Get and Delete return [ErrKeychainNotFound]
// for a missing item. An implementation must not log its arguments: the
// secret is one of them.
type Keychain interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

var (
	prepareOnce sync.Once
	errPrepare  error
	prepared    atomic.Bool
)

// PrepareProcess readies the process for opening projects. It refuses a
// RELA_RUN_AS in the environment, which would let a local launch act as
// another principal, and sets up the environment external commands run
// in. Call it once at startup; later calls return the first result.
//
// RELA_DATAENTRY_USER stays allowed. It names the local user requests run
// as, and whoever sets it is the same OS account that owns the project
// files, so it grants nothing that account lacks.
func PrepareProcess() error {
	prepareOnce.Do(func() {
		if errPrepare = principal.RefuseRunAsEnv(os.LookupEnv); errPrepare != nil {
			return
		}
		cmdexec.ApplyHostEnv()
		prepared.Store(true)
	})
	return errPrepare
}

// CommandEnv is the environment to start a helper command in, such as one
// that reveals a file in the file manager.
func CommandEnv() []string { return cmdexec.Environ() }
