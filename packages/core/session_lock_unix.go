//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package core

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockSessionFile(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return ErrSessionInUse
	}
	return err
}

// removeSessionLock unlinks the lock sidecar while still holding the flock,
// then closes the descriptor. Callers must only invoke this after the
// corresponding session file has been removed.
func removeSessionLock(lock *os.File) {
	if lock == nil {
		return
	}
	_ = os.Remove(lock.Name())
	_ = lock.Close()
}
