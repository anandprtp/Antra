package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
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
	l.recoverRenum(dir)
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
	// Fixed point: a move may only land on a name whose holder is itself moving
	// away; dropping one move can strand the next, so repeat until stable.
	run := plan
	for changed := true; changed; {
		changed = false
		moving := map[string]bool{}
		for _, m := range run {
			moving[pathKey(m.from)] = true
		}
		kept := run[:0:0]
		for _, m := range run {
			if exists(m.to) && !moving[pathKey(m.to)] {
				changed = true // someone else's file, or ours staying put: leave both alone
				continue
			}
			kept = append(kept, m)
		}
		run = kept
	}
	if len(run) == 0 {
		return nil
	}
	type staged struct{ from, tmp, to string }
	var st []staged
	var placed []staged
	n := 0
	journal := filepath.Join(dir, renumJournal)
	rollback := func() map[string]string {
		ok := true
		for i := len(placed) - 1; i >= 0; i-- {
			if renameFile(fsutil.Long(placed[i].to), fsutil.Long(placed[i].tmp)) != nil {
				ok = false
			}
		}
		for _, s := range st {
			if exists(s.tmp) && renameFile(fsutil.Long(s.tmp), fsutil.Long(s.from)) != nil {
				ok = false
			}
		}
		if ok {
			os.Remove(fsutil.Long(journal))
		}
		return nil
	}
	rec := map[string]string{} // temp base name -> original base name, for a crash mid-batch
	for _, m := range run {
		var tmp string
		for { // a leftover temp from a crash is a user's file: never reuse its name
			tmp = filepath.Join(dir, ".antra-renum-"+strconv.Itoa(n)+".tmp")
			n++
			if !exists(tmp) {
				break
			}
		}
		st = append(st, staged{m.from, tmp, m.to})
		rec[filepath.Base(tmp)] = filepath.Base(m.from)
	}
	if b, err := json.Marshal(rec); err != nil || fsutil.WriteAtomic(journal, b) != nil {
		return nil // no record, no renames: a crash could not be undone
	}
	for i, s := range st {
		if renameFile(fsutil.Long(s.from), fsutil.Long(s.tmp)) != nil {
			st = st[:i]
			return rollback()
		}
	}
	for _, s := range st {
		// never replace: the fixed point should make this impossible, but a file
		// that appeared meanwhile must abort the batch, not vanish
		if exists(s.to) || renameFile(fsutil.Long(s.tmp), fsutil.Long(s.to)) != nil {
			return rollback()
		}
		placed = append(placed, s)
	}
	os.Remove(fsutil.Long(journal))
	done := map[string]string{}
	for _, s := range st {
		done[s.from] = s.to
	}
	l.repath(done, false)
	return done
}

const renumJournal = ".antra-renum.json"

var renumTmpRE = regexp.MustCompile(`^\.antra-renum-\d+\.tmp$`)

// recoverRenum puts back the temps a crashed Renumber left, using its journal.
// A temp with no record, or whose original name is taken again, is left alone.
func (l *Library) recoverRenum(dir string) {
	jp := filepath.Join(dir, renumJournal)
	b, err := os.ReadFile(fsutil.Long(jp))
	if err != nil {
		return
	}
	var rec map[string]string
	if json.Unmarshal(b, &rec) != nil {
		return
	}
	all := true
	for tmp, orig := range rec {
		t, o := filepath.Join(dir, filepath.Base(tmp)), filepath.Join(dir, filepath.Base(orig))
		if !exists(t) {
			continue
		}
		if exists(o) || renameFile(fsutil.Long(t), fsutil.Long(o)) != nil {
			all = false
		}
	}
	if all {
		os.Remove(fsutil.Long(jp))
	}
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
	for _, p := range paths {
		if p == "" {
			continue
		}
		rel, err := filepath.Rel(l.root, absPath(p))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue // outside the library: not ours to list
		}
		b.WriteString(filepath.ToSlash(rel) + "\n")
	}
	m := filepath.Join(l.root, naming.SanitizeSegment(name, l.o.Naming.IllegalCharacterReplacement, 80)+".m3u")
	return fsutil.WriteAtomic(m, []byte(b.String()))
}
