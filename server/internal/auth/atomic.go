package auth

import (
	"os"
	"path/filepath"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/fsutil"
)

// WriteFileAtomic writes data to path through a temporary file in the same directory followed by
// a rename, so readers never see a partial file. The temporary file is created with mode 0600.
func WriteFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = fsutil.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}
