package fsutil_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/fsutil"
)

func TestRenameReplacesTheTarget(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(from, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(to)
	if err != nil || string(got) != "new" {
		t.Fatalf("target = %q, %v", got, err)
	}
}

func TestRenameReportsAMissingSource(t *testing.T) {
	dir := t.TempDir()
	if err := fsutil.Rename(filepath.Join(dir, "missing"), filepath.Join(dir, "b")); err == nil {
		t.Fatal("renaming a missing file succeeded")
	}
}
