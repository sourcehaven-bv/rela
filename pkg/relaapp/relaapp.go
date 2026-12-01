// Package relaapp opens a rela project for one local user, as a desktop
// app does. A [LocalProject] serves the data-entry API to an in-process UI
// host, runs the project's background work and evaluates its desktop
// notifications. It never serves a network listener: its handler refuses a
// request that arrives through a net/http server.
//
// The project runs without the read ACL, as the user who owns the files,
// with commands ungated and secrets in the OS keychain. The networked host
// is pkg/relaserver.
package relaapp

import (
	"errors"
	"os"
	"sync"
	"sync/atomic"

	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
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
	ErrNoKeychain = localproject.ErrNoKeychain
	// ErrInUse is returned when another window or process holds the
	// project's database.
	ErrInUse = localproject.ErrInUse
	// ErrKeychainNotFound is what a [Keychain] returns for a missing item.
	ErrKeychainNotFound = localproject.ErrKeychainNotFound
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
