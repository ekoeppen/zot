//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly && !windows

package core

import (
	"fmt"
	"os"
)

func lockSessionFile(*os.File) error {
	return fmt.Errorf("named session writer locking is unsupported on this platform")
}

func removeSessionLock(lock *os.File) {
	if lock == nil {
		return
	}
	_ = os.Remove(lock.Name())
	_ = lock.Close()
}
