package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// Row is one track of a playlist run and the file it ended up in. Out may
// carry the output facts for templates that use {codec}/{quality}; when Out.Ext
// is empty the file's own extension is used.
type Row struct {
	Track meta.Track
	Path  string
	Out   naming.Output
}

func inFolder(path, dir string) bool { return pathKey(filepath.Dir(path)) == pathKey(dir) }

// folderKeys is the identity map of the audio files directly in dir (not
// recursive), built once per run and kept up to date as copies are made.
func (l *Library) folderKeys(dir string) map[string]string {
	k := pathKey(dir)
	if m, ok := l.folderIndex[k]; ok {
		return m
	}
	m := map[string]string{}
	es, _ := os.ReadDir(fsutil.Long(dir))
	for _, e := range es {
		if e.IsDir() || !isAudio(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		keys, err := fileKeys(p)
		if err != nil {
			continue
		}
		for _, key := range keys {
			if _, ok := m[key]; !ok {
				m[key] = p
			}
		}
	}
	l.folderIndex[k] = m
	return m
}

// EnsurePlaylistCopy returns t's file inside its playlist folder, hard-linking
// (or copying) canonical there only when the folder holds no copy of the track
// under any number (BUG-PLS-2). In library mode it is canonical itself.
func (l *Library) EnsurePlaylistCopy(t meta.Track, canonical string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.org || !l.playlistFolderMode(t) || canonical == "" || !exists(canonical) {
		return canonical
	}
	dir := l.playlistDir(t.PlaylistName)
	if inFolder(canonical, dir) {
		return canonical
	}
	ext := filepath.Ext(canonical)
	// shortcut: only the extension is known here; {codec}/{quality} tokens in a playlist template render empty.
	pp := filepath.Join(dir, naming.PlaylistStem(t, l.o.Naming, naming.Output{Ext: ext})) + ext
	if pathKey(pp) == pathKey(canonical) {
		return canonical
	}
	if exists(pp) {
		return pp
	}
	idx := l.folderKeys(dir)
	for _, k := range l.trackKeys(t) {
		if p := idx[k]; p != "" && exists(p) && !l.differentRecording(t, p) {
			return p
		}
	}
	if err := os.MkdirAll(fsutil.Long(dir), 0o755); err != nil {
		return canonical
	}
	if publish(fsutil.Long(canonical), fsutil.Long(pp)) != nil { // hard link, else an exclusive copy
		return canonical
	}
	for _, k := range l.trackKeys(t) {
		if _, ok := idx[k]; !ok {
			idx[k] = pp
		}
	}
	return pp
}

// Leftovers lists .antra-renum-N.tmp files in the playlist folder that could
// not be put back (no journal entry, or the name is taken). They are user
// files: they are never deleted, only reported for attention.
func (l *Library) Leftovers(name string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.org || name == "" {
		return nil
	}
	dir := l.playlistDir(name)
	l.recoverRenum(dir)
	es, _ := os.ReadDir(fsutil.Long(dir))
	var out []string
	for _, e := range es {
		if renumTmpRE.MatchString(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// Orphans lists the audio files in the playlist folder that keep does not
// name. Read-only; the caller must pass only a complete playlist run.
func (l *Library) Orphans(name string, keep []string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.org || name == "" || l.o.PlaylistMode == "library" {
		return nil
	}
	dir := l.playlistDir(name)
	l.recoverRenum(dir)
	kept := map[string]bool{}
	for _, p := range keep {
		if p != "" {
			kept[pathKey(p)] = true
		}
	}
	es, _ := os.ReadDir(fsutil.Long(dir))
	var out []string
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		if e.Type().IsRegular() && isAudio(p) && !kept[pathKey(p)] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Prune deletes the given orphans when playlist_prune_orphans is auto; ask
// and off delete nothing (C5-R7). Only audio files inside the library go.
func (l *Library) Prune(paths []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.org || l.o.Prune != "auto" {
		return nil
	}
	var errs []error
	gone := map[string]string{}
	for _, p := range paths {
		rel, err := filepath.Rel(l.root, absPath(p))
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) || !isAudio(p) {
			errs = append(errs, fmt.Errorf("library: will not delete %q: not an audio file in the library", p))
			continue
		}
		if !l.insideRoot(filepath.Dir(absPath(p))) {
			errs = append(errs, fmt.Errorf("library: will not delete %q: its folder resolves outside the library", p))
			continue
		}
		if st, err := os.Lstat(fsutil.Long(p)); err != nil || !st.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(fsutil.Long(p)); err != nil {
			errs = append(errs, err)
			continue
		}
		gone[p] = p
	}
	if len(gone) > 0 {
		l.repath(gone, true)
	}
	return errors.Join(errs...)
}

// insideRoot resolves symlinks/junctions in dir and the root, then checks containment.
func (l *Library) insideRoot(dir string) bool {
	d, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	r, err := filepath.EvalSymlinks(l.root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(r, d)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	// EvalSymlinks does not follow Windows junctions: refuse any linked folder below the root.
	rel, err = filepath.Rel(l.root, dir)
	if err != nil {
		return false
	}
	cur := l.root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(fsutil.Long(cur))
		if err != nil || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
	}
	return true
}

// WriteManifest writes <root>/<name>.m3u with paths relative to the root,
// forward slashes. Paths outside the library are skipped.
func (l *Library) WriteManifest(name string, paths []string) error {
	if !l.org || strings.TrimSpace(name) == "" {
		return errors.New("library: no playlist name")
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, rel := range l.manifestLines(paths) {
		b.WriteString(rel + "\n")
	}
	return fsutil.WriteAtomic(l.manifestPath(name), []byte(b.String()))
}

// AppendManifest adds paths missing from an existing <root>/<name>.m3u, at the end (an auto-sync
// run downloads only what the playlist gained, GH #103). No .m3u yet: nothing to extend.
func (l *Library) AppendManifest(name string, paths []string) error {
	if !l.org || strings.TrimSpace(name) == "" {
		return errors.New("library: no playlist name")
	}
	m := l.manifestPath(name)
	old, err := os.ReadFile(fsutil.Long(m))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	txt := strings.ReplaceAll(string(old), "\r\n", "\n")
	have := map[string]bool{}
	for _, ln := range strings.Split(txt, "\n") {
		have[ln] = true
	}
	var add strings.Builder
	for _, rel := range l.manifestLines(paths) {
		if !have[rel] {
			have[rel] = true
			add.WriteString(rel + "\n")
		}
	}
	if add.Len() == 0 {
		return nil
	}
	if txt != "" && !strings.HasSuffix(txt, "\n") {
		txt += "\n"
	}
	return fsutil.WriteAtomic(m, []byte(txt+add.String()))
}

func (l *Library) manifestPath(name string) string {
	return filepath.Join(l.root, naming.SanitizeSegment(name, l.o.Naming.IllegalCharacterReplacement, 80)+".m3u")
}

// manifestLines turns paths into root-relative, forward-slash lines; paths outside the library are skipped.
func (l *Library) manifestLines(paths []string) []string {
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		rel, err := filepath.Rel(l.root, absPath(p))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue // outside the library: not ours to list
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}
