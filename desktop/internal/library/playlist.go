package library

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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

func copyFile(src, dst string) error {
	tmp := dst + ".part"
	in, err := os.Open(fsutil.Long(src))
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(fsutil.Long(tmp), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = publish(fsutil.Long(tmp), fsutil.Long(dst))
	}
	os.Remove(fsutil.Long(tmp))
	return err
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
	if os.Link(fsutil.Long(canonical), fsutil.Long(pp)) != nil && copyFile(canonical, pp) != nil {
		return canonical
	}
	for _, k := range l.trackKeys(t) {
		if _, ok := idx[k]; !ok {
			idx[k] = pp
		}
	}
	return pp
}

// Renumber renames the playlist's files to their current positions, in two
// phases through .antra-renum-N.tmp names (every destination may be another
// file of the batch). Any failure rolls the whole batch back. A destination
// held by a file outside the batch is never replaced. Returns old -> new.
func (l *Library) Renumber(name string, rows []Row) map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.org || name == "" || !l.o.Renumber || l.o.PlaylistMode == "library" {
		return nil
	}
	dir := l.playlistDir(name)
	type move struct{ from, to string }
	var plan []move
	sources, claimed := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		if r.Path == "" || !inFolder(r.Path, dir) || !exists(r.Path) {
			continue
		}
		cur := absPath(r.Path)
		ext := filepath.Ext(cur)
		out := r.Out
		if out.Ext == "" {
			out.Ext = ext
		}
		want := filepath.Join(dir, naming.PlaylistStem(r.Track, l.o.Naming, out)) + ext
		ck, wk := pathKey(cur), pathKey(want)
		if ck == wk || claimed[wk] { // already right, or the name went to an earlier row
			claimed[ck] = true
			continue
		}
		plan = append(plan, move{cur, want})
		sources[ck], claimed[wk] = true, true
	}
	var run []move
	for _, m := range plan {
		if exists(m.to) && !sources[pathKey(m.to)] {
			continue // someone else's file: leave both alone
		}
		run = append(run, m)
	}
	if len(run) == 0 {
		return nil
	}
	type staged struct{ from, tmp, to string }
	var st []staged
	var placed []staged
	n := 0
	rollback := func() map[string]string {
		for i := len(placed) - 1; i >= 0; i-- {
			renameFile(fsutil.Long(placed[i].to), fsutil.Long(placed[i].tmp))
		}
		for _, s := range st {
			renameFile(fsutil.Long(s.tmp), fsutil.Long(s.from))
		}
		return nil
	}
	for _, m := range run {
		var tmp string
		for { // a leftover temp from a crash is a user's file: never reuse its name
			tmp = filepath.Join(dir, ".antra-renum-"+strconv.Itoa(n)+".tmp")
			n++
			if !exists(tmp) {
				break
			}
		}
		if renameFile(fsutil.Long(m.from), fsutil.Long(tmp)) != nil {
			return rollback()
		}
		st = append(st, staged{m.from, tmp, m.to})
	}
	for _, s := range st {
		if renameFile(fsutil.Long(s.tmp), fsutil.Long(s.to)) != nil {
			return rollback()
		}
		placed = append(placed, s)
	}
	done := map[string]string{}
	for _, s := range st {
		done[s.from] = s.to
	}
	l.repath(done, false)
	return done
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

// WriteManifest writes <root>/<name>.m3u with paths relative to the root,
// forward slashes.
func (l *Library) WriteManifest(name string, paths []string) error {
	if !l.org || strings.TrimSpace(name) == "" {
		return errors.New("library: no playlist name")
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, p := range paths {
		if p == "" {
			continue
		}
		rel, err := filepath.Rel(l.root, absPath(p))
		if err != nil {
			rel = absPath(p) // another drive: no relative form exists
		}
		b.WriteString(filepath.ToSlash(rel) + "\n")
	}
	m := filepath.Join(l.root, naming.SanitizeSegment(name, l.o.Naming.IllegalCharacterReplacement, 80)+".m3u")
	return fsutil.WriteAtomic(m, []byte(b.String()))
}
