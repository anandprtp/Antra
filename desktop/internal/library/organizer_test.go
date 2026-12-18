package library

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

var outFLAC = naming.Output{Ext: ".flac", Bits: 16, Rate: 44100}

func opts(root string) Options {
	return Options{Root: root, Naming: naming.Defaults(), Conflict: "skip", LibraryMode: "smart_dedup",
		PlaylistMode: "playlist_folder", Renumber: true, Prune: "ask"}
}

func mustOpen(t *testing.T, o Options) *Library {
	t.Helper()
	l, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func trk(title, artist, album, isrc string, n int) meta.Track {
	return meta.Track{Title: title, Artist: artist, Artists: []string{artist}, Album: album, AlbumArtist: artist,
		ISRC: isrc, Year: 2004, TrackNumber: n, DiscNumber: 1, Kind: "album"}
}

// tagged writes a real FLAC (tag testdata) at path, tagged from t.
func tagged(t *testing.T, path string, tk meta.Track) {
	t.Helper()
	b, err := os.ReadFile("../tag/testdata/t.flac")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := path + ".tmp.flac" // tag.Write goes by extension; a .part is tagged under a .flac name
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		t.Fatal(err)
	}
	f := tag.Fields{Title: tk.Title, Artists: tk.Artists, Album: tk.Album, ISRC: tk.ISRC, Track: tk.TrackNumber, Disc: tk.DiscNumber}
	if err := tag.Write(tmp, f, tag.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// download places tk like a job would: Target, a tagged .part, Place.
func download(t *testing.T, l *Library, tk meta.Track) (final string, skipped bool, existing string) {
	t.Helper()
	p, ex, skip, err := l.Target(tk, outFLAC)
	if err != nil {
		t.Fatal(err)
	}
	if skip {
		return ex, true, ex
	}
	tagged(t, p+".part", tk)
	final, err = l.Place(context.Background(), tk, p+".part", outFLAC)
	if err != nil {
		t.Fatal(err)
	}
	return final, false, ex
}

func samePath(a, b string) bool { return pathKey(a) == pathKey(b) }

func TestDedupAcrossTemplates(t *testing.T) {
	root := t.TempDir()
	tk := trk("Song", "A", "Alb", "USABC0000001", 3)
	first, skipped, _ := download(t, mustOpen(t, opts(root)), tk)
	if skipped || !strings.HasSuffix(filepath.ToSlash(first), "A/2004 - Alb/03 - Song.flac") {
		t.Fatalf("first placement %q skipped=%v", first, skipped)
	}
	o := opts(root)
	o.Naming.FolderStructureTemplate = "{artist}/{album}/"
	o.Naming.AlbumTrackFilenameTemplate = "{title} [{isrc}]"
	_, ex, skip, err := mustOpen(t, o).Target(tk, outFLAC)
	if err != nil || !skip || !samePath(ex, first) {
		t.Fatalf("template B: skip=%v existing=%q err=%v", skip, ex, err)
	}
	// Without the state file the tags alone must still find it.
	os.Remove(filepath.Join(root, stateFile))
	_, ex, skip, _ = mustOpen(t, o).Target(tk, outFLAC)
	if !skip || !samePath(ex, first) {
		t.Fatalf("scan only: skip=%v existing=%q", skip, ex)
	}
}

func TestISRCVeto(t *testing.T) {
	root := t.TempDir()
	studio := trk("Still Do", "Anne", "Stars", "USAAA0000001", 2)
	first, _, _ := download(t, mustOpen(t, opts(root)), studio)

	l := mustOpen(t, opts(root))
	live := studio
	live.ISRC, live.TrackNumber = "USAAA0000099", 15
	if _, _, skip, _ := l.Target(live, outFLAC); skip {
		t.Fatal("different ISRC was taken as a duplicate")
	}
	if _, ex, skip, _ := l.Target(studio, outFLAC); !skip || !samePath(ex, first) {
		t.Fatal("same ISRC not a duplicate")
	}
	noISRC := studio
	noISRC.ISRC = ""
	if _, _, skip, _ := l.Target(noISRC, outFLAC); !skip {
		t.Fatal("unknown ISRC on our side vetoed")
	}

	// A file that carries no ISRC never vetoes either (BUG-3).
	root2 := t.TempDir()
	other := studio
	other.ISRC, other.Album = "", "Elsewhere"
	tagged(t, filepath.Join(root2, "x", "song.flac"), other)
	if _, _, skip, _ := mustOpen(t, opts(root2)).Target(live, outFLAC); !skip {
		t.Fatal("untagged ISRC on the file vetoed")
	}
}

func TestConflictBehaviours(t *testing.T) {
	tk := trk("Song", "A", "Alb", "USABC0000001", 3)
	setup := func(t *testing.T, conflict string) (string, *Library) {
		root := t.TempDir()
		first, _, _ := download(t, mustOpen(t, opts(root)), tk)
		o := opts(root)
		o.Conflict = conflict
		return first, mustOpen(t, o)
	}
	t.Run("skip", func(t *testing.T) {
		first, l := setup(t, "skip")
		before, _ := os.ReadFile(first)
		_, ex, skip, _ := l.Target(tk, outFLAC)
		after, _ := os.ReadFile(first)
		if !skip || !samePath(ex, first) || string(before) != string(after) {
			t.Fatal("skip did not keep the file")
		}
	})
	t.Run("append_counter", func(t *testing.T) {
		first, l := setup(t, "append_counter")
		final, skipped, _ := download(t, l, tk)
		if skipped || filepath.Base(final) != "03 - Song (2).flac" {
			t.Fatalf("got %q skipped=%v", final, skipped)
		}
		if _, err := os.Stat(first); err != nil {
			t.Fatal("original gone")
		}
	})
	t.Run("overwrite", func(t *testing.T) {
		first, l := setup(t, "overwrite")
		p, _, skip, _ := l.Target(tk, outFLAC)
		if skip || !samePath(p, first) {
			t.Fatalf("overwrite target %q skip=%v", p, skip)
		}
		changed := tk
		changed.Album = "Changed"
		tagged(t, p+".part", changed)
		want, _ := os.ReadFile(p + ".part")
		final, err := l.Place(context.Background(), tk, p+".part", outFLAC)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(final)
		if string(got) != string(want) {
			t.Fatal("not replaced")
		}
		if _, err := os.Stat(p + ".part"); !os.IsNotExist(err) {
			t.Fatal(".part left behind")
		}
	})
	t.Run("tag_only", func(t *testing.T) {
		first, l := setup(t, "tag_only")
		p, ex, skip, _ := l.Target(tk, outFLAC)
		if !skip || !samePath(ex, first) || !samePath(p, first) {
			t.Fatalf("tag_only path=%q existing=%q skip=%v", p, ex, skip)
		}
	})
	t.Run("untagged existing never gets (2)", func(t *testing.T) {
		root := t.TempDir()
		l := mustOpen(t, opts(root))
		p, _, _, _ := l.Target(tk, outFLAC)
		os.MkdirAll(filepath.Dir(p), 0o755)
		b, _ := os.ReadFile("testdata/tiny.flac")
		os.WriteFile(p, b, 0o644)
		p2, ex, skip, _ := mustOpen(t, opts(root)).Target(tk, outFLAC)
		if !skip || !samePath(ex, p) || strings.Contains(p2, "(2)") {
			t.Fatalf("path=%q existing=%q skip=%v", p2, ex, skip)
		}
	})
	t.Run("different tagged file gets (2) in skip", func(t *testing.T) {
		root := t.TempDir()
		p, _, _, _ := mustOpen(t, opts(root)).Target(tk, outFLAC)
		tagged(t, p, trk("Song", "Somebody Else", "Other", "USZZZ0000001", 3))
		p2, _, skip, _ := mustOpen(t, opts(root)).Target(tk, outFLAC)
		if skip || filepath.Base(p2) != "03 - Song (2).flac" {
			t.Fatalf("path=%q skip=%v", p2, skip)
		}
	})
}

func TestFullAlbumsSkipsIndex(t *testing.T) {
	root := t.TempDir()
	tk := trk("Song", "A", "Alb", "USABC0000001", 3)
	first, _, _ := download(t, mustOpen(t, opts(root)), tk)
	best := tk
	best.Album = "Best Of"
	if _, ex, skip, _ := mustOpen(t, opts(root)).Target(best, outFLAC); !skip || !samePath(ex, first) {
		t.Fatal("smart_dedup should find it")
	}
	o := opts(root)
	o.LibraryMode = "full_albums"
	p, _, skip, _ := mustOpen(t, o).Target(best, outFLAC)
	if skip || !strings.Contains(filepath.ToSlash(p), "/2004 - Best Of/") {
		t.Fatalf("full_albums path=%q skip=%v", p, skip)
	}
	// The exact path is still checked.
	if _, _, skip, _ := mustOpen(t, o).Target(tk, outFLAC); !skip {
		t.Fatal("full_albums re-downloads a file at its own path")
	}
}

func audioIn(t *testing.T, dir string) []string {
	t.Helper()
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		if isAudio(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func playlistRun(t *testing.T, root string, tracks []meta.Track) {
	t.Helper()
	l := mustOpen(t, opts(root))
	var rows []Row
	for i, tk := range tracks {
		tk.PlaylistName, tk.PlaylistPosition, tk.Kind = "Liked", i+1, "playlist"
		final, _, _ := download(t, l, tk)
		rows = append(rows, Row{Track: tk, Path: l.EnsurePlaylistCopy(tk, final)})
	}
	l.Renumber("Liked", rows)
}

func TestPlaylistPrependNoDuplicates(t *testing.T) {
	root := t.TempDir()
	a, b, c := trk("Alpha", "X", "A1", "USXXX0000001", 1), trk("Bravo", "Y", "B1", "USXXX0000002", 1), trk("Charlie", "Z", "C1", "USXXX0000003", 1)
	d, e := trk("Delta", "W", "D1", "USXXX0000004", 1), trk("Echo", "V", "E1", "USXXX0000005", 1)
	dir := filepath.Join(root, "Liked")
	runs := [][]meta.Track{{a, b, c}, {d, a, b, c}, {e, d, a, b, c}}
	for i, r := range runs {
		playlistRun(t, root, r)
		if got := audioIn(t, dir); len(got) != 3+i {
			t.Fatalf("run %d: %d files %v", i+1, len(got), got)
		}
	}
	want := []string{"01 - Echo.flac", "02 - Delta.flac", "03 - Alpha.flac", "04 - Bravo.flac", "05 - Charlie.flac"}
	if got := audioIn(t, dir); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names %v", got)
	}
}

func TestRenumberRollback(t *testing.T) {
	// 3 files: renames 1-3 stage them aside, 4-6 drop them on their new names.
	for _, failAt := range []int{2, 5} {
		root := t.TempDir()
		l := mustOpen(t, opts(root))
		dir := filepath.Join(root, "Mix")
		var rows []Row
		for i, n := range []string{"Alpha", "Bravo", "Charlie"} {
			tk := trk(n, "X", "Alb", "", i+1)
			tk.PlaylistName, tk.PlaylistPosition = "Mix", i+2 // everything shifts by one
			p := filepath.Join(dir, "0"+string(rune('1'+i))+" - "+n+".flac")
			tagged(t, p, tk)
			rows = append(rows, Row{Track: tk, Path: p})
		}
		before := audioIn(t, dir)
		calls := 0
		old := renameFile
		renameFile = func(a, b string) error {
			calls++
			if calls == failAt {
				return errors.New("injected")
			}
			return old(a, b)
		}
		got := l.Renumber("Mix", rows)
		renameFile = old
		if len(got) != 0 {
			t.Fatalf("fail at %d: renamed %v", failAt, got)
		}
		es, _ := os.ReadDir(dir)
		var all []string
		for _, e := range es {
			all = append(all, e.Name())
		}
		if strings.Join(audioIn(t, dir), "|") != strings.Join(before, "|") || len(all) != 3 {
			t.Fatalf("fail at %d: after rollback %v (want %v)", failAt, all, before)
		}
	}
}

func TestPlaylistCopyFoundUnderOldNumber(t *testing.T) {
	root := t.TempDir()
	l := mustOpen(t, opts(root))
	tk := trk("Song", "A", "Alb", "USABC0000001", 3)
	album, _, _ := download(t, l, tk) // filed under its album
	old := filepath.Join(root, "Mix", "07 - Song.flac")
	tagged(t, old, tk) // copy from an earlier run, old position
	tk.PlaylistName, tk.PlaylistPosition = "Mix", 2
	if got := l.EnsurePlaylistCopy(tk, album); !samePath(got, old) {
		t.Fatalf("got %q, want the old copy", got)
	}
	if n := len(audioIn(t, filepath.Join(root, "Mix"))); n != 1 {
		t.Fatalf("%d files in the playlist folder", n)
	}
	other := trk("Other", "B", "Alb", "USABC0000002", 4)
	b, _, _ := download(t, l, other)
	other.PlaylistName, other.PlaylistPosition = "Mix", 3
	if got := l.EnsurePlaylistCopy(other, b); filepath.Base(got) != "03 - Other.flac" || !exists(got) {
		t.Fatalf("new copy %q", got)
	}
}

func TestOrphansReportOnly(t *testing.T) {
	for _, mode := range []string{"ask", "off", "auto"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			o := opts(root)
			o.Prune = mode
			l := mustOpen(t, o)
			dir := filepath.Join(root, "Mix")
			paths := map[string]string{}
			for _, n := range []string{"a", "b", "c", "d"} {
				paths[n] = filepath.Join(dir, n+".flac")
				tagged(t, paths[n], trk(n, "X", "Alb", "", 1))
			}
			os.WriteFile(filepath.Join(dir, "cover.jpg"), []byte("x"), 0o644)
			orph := l.Orphans("Mix", []string{paths["a"], paths["d"]})
			if len(orph) != 2 || !samePath(orph[0], paths["b"]) || !samePath(orph[1], paths["c"]) {
				t.Fatalf("orphans %v", orph)
			}
			if err := l.Prune(orph[:1]); err != nil {
				t.Fatal(err)
			}
			got := audioIn(t, dir)
			want := "a.flac|b.flac|c.flac|d.flac"
			if mode == "auto" {
				want = "a.flac|c.flac|d.flac"
			}
			if strings.Join(got, "|") != want {
				t.Fatalf("%s left %v", mode, got)
			}
			if _, err := os.Stat(filepath.Join(dir, "cover.jpg")); err != nil {
				t.Fatal("non-audio file touched")
			}
		})
	}
}

func TestPruneRefusesOutsideRoot(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	o := opts(root)
	o.Prune = "auto"
	victim := filepath.Join(other, "keep.flac")
	os.WriteFile(victim, []byte("x"), 0o644)
	if err := mustOpen(t, o).Prune([]string{victim}); err == nil {
		t.Fatal("no error for a path outside the library")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("deleted a file outside the library")
	}
}

func TestLibraryModePlaylist(t *testing.T) {
	root := t.TempDir()
	o := opts(root)
	o.PlaylistMode = "library"
	l := mustOpen(t, o)
	tk := trk("Song", "A", "Alb", "USABC0000001", 3)
	tk.PlaylistName, tk.PlaylistPosition, tk.Kind = "Mix", 5, "playlist"
	final, _, _ := download(t, l, tk)
	if !strings.HasSuffix(filepath.ToSlash(final), "A/2004 - Alb/03 - Song.flac") {
		t.Fatalf("library mode path %q", final)
	}
	if got := l.EnsurePlaylistCopy(tk, final); got != final {
		t.Fatalf("copy made: %q", got)
	}
	if err := l.WriteManifest("Mix", []string{final}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "Mix.m3u"))
	if string(b) != "#EXTM3U\nA/2004 - Alb/03 - Song.flac\n" {
		t.Fatalf("m3u %q", b)
	}
	// GH #103: an auto-sync run appends what the playlist gained, keeps the rest, adds nothing twice
	tk2 := trk("New", "B", "Alb2", "USABC0000002", 1)
	tk2.PlaylistName, tk2.PlaylistPosition, tk2.Kind = "Mix", 6, "playlist"
	final2, _, _ := download(t, l, tk2)
	if err := l.AppendManifest("Mix", []string{final2, final}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(root, "Mix.m3u"))
	if got, want := string(b), "#EXTM3U\nA/2004 - Alb/03 - Song.flac\n"+strings.TrimPrefix(filepath.ToSlash(final2), filepath.ToSlash(root)+"/")+"\n"; got != want {
		t.Fatalf("appended m3u %q, want %q", got, want)
	}
	if err := l.AppendManifest("Nope", []string{final2}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Nope.m3u")); !os.IsNotExist(err) {
		t.Fatalf("append created a manifest that never existed: %v", err)
	}
}

func TestStateCompatPython(t *testing.T) {
	root := t.TempDir()
	b, err := os.ReadFile("testdata/python_state.json")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if runtime.GOOS != "windows" {
		s = strings.ReplaceAll(s, `\\`, "/")
	}
	esc, _ := json.Marshal(root)
	s = strings.ReplaceAll(s, "__ROOT__", string(esc[1:len(esc)-1]))
	os.WriteFile(filepath.Join(root, stateFile), []byte(s), 0o644)
	p := filepath.Join(root, "Elsewhere", "zzz.opus")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("x"), 0o644)

	l := mustOpen(t, opts(root))
	byISRC := trk("Something else", "Nobody", "None", "USSM11600001", 1)
	if _, ex, skip, _ := l.Target(byISRC, outFLAC); !skip || !samePath(ex, p) {
		t.Fatalf("ISRC key from the Python state not used: skip=%v ex=%q", skip, ex)
	}
	// Same normalisation as Python: accents folded, punctuation dropped.
	byText := meta.Track{Title: "Café Déjà Vu (Live)", Artists: []string{"Beyoncé", "Jay-Z"}, Album: "Other", Kind: "album", TrackNumber: 9}
	if _, ex, skip, _ := l.Target(byText, outFLAC); !skip || !samePath(ex, p) {
		t.Fatalf("title key from the Python state not used: skip=%v ex=%q", skip, ex)
	}
	failed := trk("Gone", "X", "Y", "USXX00000009", 1)
	if _, _, skip, _ := l.Target(failed, outFLAC); skip {
		t.Fatal("a FAILED entry counted as downloaded")
	}
}

func TestCorruptStateRenamed(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, stateFile), []byte("{not json"), 0o644)
	l := mustOpen(t, opts(root))
	got, err := os.ReadFile(filepath.Join(root, stateFile+".corrupt"))
	if err != nil || string(got) != "{not json" {
		t.Fatalf("corrupt copy %q %v", got, err)
	}
	download(t, l, trk("Song", "A", "Alb", "USABC0000001", 3))
	var st map[string]any
	b, _ := os.ReadFile(filepath.Join(root, stateFile))
	if err := json.Unmarshal(b, &st); err != nil || st["TRACK:isrc:usabc0000001"] == nil {
		t.Fatalf("fresh state %s %v", b, err)
	}
}

func titleOf(t *testing.T, p string) string {
	t.Helper()
	f, err := tag.Read(p)
	if err != nil {
		t.Fatal(err)
	}
	return f.Title
}

// Review case: {track} template, an orphan kept (ask) holds the last number,
// the playlist prepends one song. No rename may land on a file that stays.
func TestRenumberNeverReplacesAStayingFile(t *testing.T) {
	root := t.TempDir()
	o := opts(root)
	o.Naming.AlbumTrackFilenameTemplate = "{track}"
	l := mustOpen(t, o)
	dir := filepath.Join(root, "Mix")
	mk := func(name, title string, pos int) Row {
		tk := trk(title, "X", "Alb", "", 1)
		tk.PlaylistName, tk.PlaylistPosition, tk.Kind = "Mix", pos, "playlist"
		p := filepath.Join(dir, name)
		tagged(t, p, tk)
		return Row{Track: tk, Path: p}
	}
	alpha, bravo := mk("01.flac", "Alpha", 2), mk("02.flac", "Bravo", 3)
	mk("03.flac", "Old", 9) // orphan, kept in ask mode
	fresh := mk("01 (2).flac", "New", 1)
	l.Renumber("Mix", []Row{fresh, alpha, bravo})
	want := map[string]string{"01.flac": "Alpha", "02.flac": "Bravo", "03.flac": "Old", "01 (2).flac": "New"}
	got := audioIn(t, dir)
	if len(got) != len(want) {
		t.Fatalf("files %v", got)
	}
	for name, title := range want {
		if tt := titleOf(t, filepath.Join(dir, name)); tt != title {
			t.Fatalf("%s holds %q, want %q", name, tt, title)
		}
	}
	// Without the orphan the same batch does go through.
	os.Remove(filepath.Join(dir, "03.flac"))
	if got := mustOpen(t, o).Renumber("Mix", []Row{fresh, alpha, bravo}); len(got) != 3 {
		t.Fatalf("renamed %v", got)
	}
	for name, title := range map[string]string{"01.flac": "New", "02.flac": "Alpha", "03.flac": "Bravo"} {
		if tt := titleOf(t, filepath.Join(dir, name)); tt != title {
			t.Fatalf("%s holds %q, want %q", name, tt, title)
		}
	}
}

func TestRenumberLeftoversRestoredOrReported(t *testing.T) {
	root := t.TempDir()
	l := mustOpen(t, opts(root))
	dir := filepath.Join(root, "Mix")
	tagged(t, filepath.Join(dir, ".antra-renum-3.tmp"), trk("B", "X", "Alb", "", 1))
	os.WriteFile(filepath.Join(dir, ".antra-renum-7.tmp"), []byte("mystery"), 0o644)
	os.WriteFile(filepath.Join(dir, renumJournal), []byte(`{".antra-renum-3.tmp":"02 - B.flac"}`), 0o644)
	if o := l.Orphans("Mix", nil); len(o) != 1 || filepath.Base(o[0]) != "02 - B.flac" {
		t.Fatalf("orphans after recovery %v", o)
	}
	left := l.Leftovers("Mix")
	if len(left) != 1 || filepath.Base(left[0]) != ".antra-renum-7.tmp" {
		t.Fatalf("leftovers %v", left)
	}
	if b, _ := os.ReadFile(left[0]); string(b) != "mystery" {
		t.Fatal("unrecorded temp touched")
	}
	if exists(filepath.Join(dir, renumJournal)) {
		t.Fatal("journal kept after a full restore")
	}
}

func TestOverwriteOtherExtensionNotExisting(t *testing.T) {
	root := t.TempDir()
	o := opts(root)
	o.Conflict = "overwrite"
	l := mustOpen(t, o)
	tk := trk("Song", "A", "Alb", "USABC0000001", 3)
	p, _, _, _ := l.Target(tk, outFLAC)
	mp3 := strings.TrimSuffix(p, ".flac") + ".mp3"
	os.MkdirAll(filepath.Dir(mp3), 0o755)
	os.WriteFile(mp3, []byte("x"), 0o644)
	if p2, ex, skip, _ := l.Target(tk, outFLAC); skip || ex != "" || !samePath(p2, p) {
		t.Fatalf("path=%q existing=%q skip=%v", p2, ex, skip)
	}
}

func TestCorruptStateNotOverwrittenWhenRenameFails(t *testing.T) {
	root := t.TempDir()
	sp := filepath.Join(root, stateFile)
	os.WriteFile(sp, []byte("{not json"), 0o644)
	os.MkdirAll(filepath.Join(sp+".corrupt", "busy"), 0o755) // the rename target is a non-empty folder
	l := mustOpen(t, opts(root))
	download(t, l, trk("Song", "A", "Alb", "USABC0000001", 3))
	if b, _ := os.ReadFile(sp); string(b) != "{not json" {
		t.Fatalf("corrupt state overwritten: %q", b)
	}
}

func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if os.Symlink(target, link) == nil {
		return
	}
	if runtime.GOOS == "windows" {
		if exec.Command("cmd", "/c", "mklink", "/J", link, target).Run() == nil {
			return
		}
	}
	t.Skip("no symlink or junction here")
}

func TestPruneRefusesLinkEscape(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	victim := filepath.Join(other, "keep.flac")
	os.WriteFile(victim, []byte("x"), 0o644)
	linkDir(t, other, filepath.Join(root, "Mix"))
	o := opts(root)
	o.Prune = "auto"
	if err := mustOpen(t, o).Prune([]string{filepath.Join(root, "Mix", "keep.flac")}); err == nil {
		t.Fatal("no error for a file reached through a link")
	}
	if !exists(victim) {
		t.Fatal("deleted a file outside the library through a link")
	}
}

func TestManifestSkipsOutsideRoot(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	l := mustOpen(t, opts(root))
	in := filepath.Join(root, "A", "x.flac")
	if err := l.WriteManifest("Mix", []string{filepath.Join(other, "y.flac"), in}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Mix.m3u")); string(b) != "#EXTM3U\nA/x.flac\n" {
		t.Fatalf("m3u %q", b)
	}
}

func TestRenumberDuplicateRow(t *testing.T) {
	// The same song twice in a playlist is one file: the second row must not
	// add a second move from it (that failed and rolled the batch back forever).
	root := t.TempDir()
	a, b, c := trk("Alpha", "X", "A1", "USXXX0000001", 1), trk("Bravo", "Y", "B1", "USXXX0000002", 1), trk("Charlie", "Z", "C1", "USXXX0000003", 1)
	playlistRun(t, root, []meta.Track{a, b})
	playlistRun(t, root, []meta.Track{c, a, b, b})
	want := []string{"01 - Charlie.flac", "02 - Alpha.flac", "03 - Bravo.flac"}
	if got := audioIn(t, filepath.Join(root, "Liked")); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("names %v", got)
	}
}
