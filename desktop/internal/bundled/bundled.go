// Package bundled unpacks the ffmpeg and fpcalc that a release Windows build carries inside Antra.exe,
// so the app ships as one file. Other builds embed nothing: the AppImage and the .app carry them as files.
package bundled

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

var (
	mu   sync.Mutex
	done = map[string]string{}
)

// Path returns the unpacked copy of the embedded file name (e.g. "ffmpeg.exe"), or "" when this build
// embeds none or it cannot be written. The folder is named by the content hash, so a new release never
// runs an older copy and two running copies agree on the bytes.
func Path(name string) string {
	return path(files, name)
}

func path(fsys fs.FS, name string) string {
	mu.Lock()
	defer mu.Unlock()
	if p, ok := done[name]; ok {
		return p
	}
	b, err := fs.ReadFile(fsys, "bin/"+name)
	if err != nil || len(b) == 0 {
		return ""
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	dir := filepath.Join(base, "Antra", "bin", hex.EncodeToString(sum[:8]))
	p := filepath.Join(dir, name)
	if st, err := os.Stat(p); err != nil || st.Size() != int64(len(b)) {
		if os.MkdirAll(dir, 0o755) != nil {
			return ""
		}
		tmp, err := os.CreateTemp(dir, name+".*.part")
		if err != nil {
			return ""
		}
		_, werr := tmp.Write(b)
		cerr := tmp.Close()
		if werr != nil || cerr != nil || os.Rename(tmp.Name(), p) != nil {
			os.Remove(tmp.Name())
			if st, err := os.Stat(p); err != nil || st.Size() != int64(len(b)) { // another copy may have won the rename
				return ""
			}
		}
	}
	done[name] = p
	return p
}
