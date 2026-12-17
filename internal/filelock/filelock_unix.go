//go:build !windows

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// oNoFollow refuses to open the lock file through a symlink.
const oNoFollow = unix.O_NOFOLLOW

// tryLock takes an exclusive, non-blocking BSD lock and reports whether it
// got it. flock rather than fcntl: a POSIX record lock is dropped when the
// process closes ANY descriptor of the file, flock is tied to this one.
func tryLock(f *os.File) (bool, error) {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

func unlockFile(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_UN)
}
