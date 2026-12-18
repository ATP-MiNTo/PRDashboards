//go:build windows

package fsutil

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// renameAttempts and renameStep bound the retry: 5 tries with 20, 40, 60 and 80 ms between them.
const (
	renameAttempts = 5
	renameStep     = 20 * time.Millisecond
)

func rename(from, to string) error {
	var err error
	for i := 0; i < renameAttempts; i++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		if i < renameAttempts-1 {
			time.Sleep(time.Duration(i+1) * renameStep)
		}
	}
	return err
}
