package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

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
	sources, claimed, seen := map[string]bool{}, map[string]bool{}, map[string]bool{}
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
		if seen[ck] { // the same song twice is one file: the first row decides
			continue
		}
		seen[ck] = true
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
