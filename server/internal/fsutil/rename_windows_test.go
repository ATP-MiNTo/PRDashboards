//go:build windows

package fsutil_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/fsutil"
)

// A handle opened without delete sharing blocks the rename until it is closed; the retry waits.
func TestRenameWaitsForAHeldTarget(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(from, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = held.Close()
	}()
	if err := fsutil.Rename(from, to); err != nil {
		t.Fatalf("rename did not wait for the held target: %v", err)
	}
}
