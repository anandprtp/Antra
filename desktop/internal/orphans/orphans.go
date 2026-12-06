// Package orphans keeps the paths of leftover playlist files in Go. The webview only
// ever holds an opaque set id; Delete re-checks every path before touching disk.
package orphans

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
)

// keep bounds the sets held; dropping one only loses the delete button, never a file.
const keep = 8

var (
	mu   sync.Mutex
	sets []set // oldest first
)

type set struct {
	id    string
	paths []string
}

// Register stores paths and returns an opaque id ("" for an empty list).
func Register(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	id := hex.EncodeToString(b)
	mu.Lock()
	defer mu.Unlock()
	sets = append(sets, set{id, append([]string(nil), paths...)})
	for len(sets) > keep {
		sets = sets[1:]
	}
	return id
}

// take returns a set and removes it, so a double click cannot run twice.
func take(id string) ([]string, bool) {
	mu.Lock()
	defer mu.Unlock()
	for i, s := range sets {
		if s.id == id {
			sets = append(sets[:i], sets[i+1:]...)
			return s.paths, true
		}
	}
	return nil, false
}

// Dismiss forgets a set; the files stay.
func Dismiss(id string) { take(id) }

var ErrGone = errors.New("that list of leftover files is no longer available")

// Delete removes the files of one set that are inside root, have an audio extension and
// are regular files (Lstat: a symlink is never followed). It returns how many were removed;
// the error says how many were refused or failed.
func Delete(id, root string) (int, error) {
	paths, ok := take(id)
	if !ok {
		return 0, ErrGone
	}
	if strings.TrimSpace(root) == "" {
		return 0, errors.New("no music folder is chosen")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return 0, errors.New("the music folder could not be resolved")
	}
	deleted, failed := 0, 0
	for _, p := range paths {
		if !deletable(p, rootAbs) || os.Remove(fsutil.Long(p)) != nil {
			failed++
			continue
		}
		deleted++
	}
	if failed > 0 {
		return deleted, fmt.Errorf("%d file(s) could not be removed", failed)
	}
	return deleted, nil
}

func deletable(p, rootAbs string) bool {
	abs, err := filepath.Abs(p)
	if err != nil || !audio(filepath.Ext(abs)) {
		return false
	}
	// Rel, not a string prefix: "C:\Music-other" is not inside "C:\Music".
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	info, err := os.Lstat(fsutil.Long(abs))
	return err == nil && info.Mode().IsRegular()
}

func audio(ext string) bool {
	switch strings.ToLower(ext) {
	case ".flac", ".mp3", ".aac", ".m4a", ".mp4", ".opus":
		return true
	}
	return false
}
