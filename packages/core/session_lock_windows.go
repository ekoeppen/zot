package core

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockSessionFile(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrSessionInUse
	}
	return err
}

// removeSessionLock closes the lock handle before removing the sidecar on
// Windows, where an open handle without delete-sharing blocks os.Remove.
// If another process opens the lock file before Remove runs, Remove fails
// with a sharing violation and leaves the active lock intact.
func removeSessionLock(lock *os.File) {
	if lock == nil {
		return
	}
	name := lock.Name()
	_ = lock.Close()
	_ = os.Remove(name)
}
