package browserlogin

import (
	"io/fs"
	"os"
	"path/filepath"
)

// SweepStale removes sign-in profiles (MkdirTemp "antra_<family>_login_*") left in tmp when the app quit
// before Capture's cleanup finished. Call it at start, before any login. Only real folders are removed:
// a file, a symlink or a junction with that name is left alone, so nothing outside tmp is ever reached.
func SweepStale(tmp string) {
	ms, _ := filepath.Glob(filepath.Join(tmp, "antra_*_login_*"))
	for _, p := range ms {
		if fi, err := os.Lstat(p); err == nil && fi.Mode().Type() == fs.ModeDir {
			_ = os.RemoveAll(p) // a profile still locked is retried at the next start
		}
	}
}
