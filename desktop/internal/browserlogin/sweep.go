package browserlogin

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// staleAge is how old a sign-in profile must be before SweepStale removes it. A login gives up after
// 5 minutes at most, so an older profile has no live login; a younger one may belong to a second
// instance of the app that is signing in right now, and is left alone.
var staleAge = time.Hour

// SweepStale removes sign-in profiles (MkdirTemp "antra_<family>_login_*") left in tmp when the app quit
// before Capture's cleanup finished. Call it at start, before any login. Only real folders older than
// staleAge are removed: a file, a symlink or a junction with that name is left alone, so nothing
// outside tmp is ever reached. Names are matched by hand, not by Glob, so a "[" in tmp is harmless.
func SweepStale(tmp string) {
	es, _ := os.ReadDir(tmp)
	for _, e := range es {
		n := e.Name()
		if !strings.HasPrefix(n, "antra_") || !strings.Contains(n[len("antra_"):], "_login_") {
			continue
		}
		p := filepath.Join(tmp, n)
		if fi, err := os.Lstat(p); err == nil && fi.Mode().Type() == fs.ModeDir && time.Since(fi.ModTime()) > staleAge {
			_ = os.RemoveAll(p) // a profile still locked is retried at the next start
		}
	}
}
