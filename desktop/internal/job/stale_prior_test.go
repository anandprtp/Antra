package job

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// TestRenumberedThenRetryKeepsFiles (R2): a complete playlist run renumbers an old copy; the retry of its failed row
// then gets a stale Prior path. Auto prune must neither delete nor offer the renamed file, and the .m3u lists only
// files that exist. The first run reports where Renumber moved files so the queue can store it.
func TestRenumberedThenRetryKeepsFiles(t *testing.T) {
	var rec []string
	hooks(t, &rec)
	root := t.TempDir()
	lib, err := library.Open(library.Options{Root: root, Naming: naming.Defaults(), Renumber: true, Prune: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	pl := func(id string, pos int) meta.Track {
		return meta.Track{RowID: id, Title: "Song " + id, Artist: "X", Artists: []string{"X"}, PlaylistName: "PL", PlaylistPosition: pos, Kind: "playlist"}
	}
	dir := filepath.Join(root, "PL")
	at := func(tr meta.Track) string {
		return filepath.Join(dir, naming.PlaylistStem(tr, naming.Defaults(), naming.Output{Ext: ".flac"})+".flac")
	}
	write := func(p string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("fLaC"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, b, c := pl("a", 1), pl("b", 2), pl("c", 3)
	oldC := at(pl("c", 1)) // left by an older sync where C was first
	write(oldC)
	failB := true
	stub(t, func(_ context.Context, tr meta.Track, _ func(d, tot int64)) (Result, error) {
		switch tr.RowID {
		case "c":
			return Result{Path: oldC, Skipped: true}, nil
		case "b":
			if failB {
				return Result{}, errors.New("no source")
			}
		}
		p := at(tr)
		write(p)
		return Result{Path: p}, nil
	})
	cfg := Config{Complete: true, Files: Files{Prune: "auto"}}
	s1 := DownloadRelease(ctx, nil, lib, []meta.Track{a, b, c}, cfg, func(RowEvent) {})
	newC := at(c)
	if _, err := os.Stat(newC); err != nil || s1.Moved[oldC] != newC {
		t.Fatalf("renumber: %v moved %v", err, s1.Moved)
	}
	// retry B with the paths the queue had before the fix: C still at its old name
	failB = false
	cfg.Prior = []Prior{{Track: a, Path: at(a)}, {Track: c, Path: oldC}}
	s2 := DownloadRelease(ctx, nil, lib, []meta.Track{b}, cfg, func(RowEvent) {})
	if _, err := os.Stat(newC); err != nil {
		t.Fatalf("renamed playlist file deleted: %v (pruned %v)", err, s2.Pruned)
	}
	if len(s2.Pruned) != 0 || len(s2.Orphans) != 0 {
		t.Fatalf("pruned %v orphans %v", s2.Pruned, s2.Orphans)
	}
	m, err := os.ReadFile(filepath.Join(root, "PL.m3u"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n")[1:] {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(strings.TrimSpace(l)))); err != nil {
			t.Fatalf(".m3u lists a missing file %q", l)
		}
	}
}

// TestLostRowsNeverAutoPrune (R2): a job that lost rows (Dismiss) only reports orphans.
func TestLostRowsNeverAutoPrune(t *testing.T) {
	var rec []string
	hooks(t, &rec)
	stub(t, func(_ context.Context, tr meta.Track, _ func(d, tot int64)) (Result, error) {
		return Result{Path: filepath.Join("lib", "PL", tr.RowID+".flac")}, nil
	})
	p := &recPlacer{rec: &rec, orph: []string{filepath.Join("lib", "PL", "dismissed.flac")}}
	tr := meta.Track{RowID: "a", Title: "A", PlaylistName: "PL", PlaylistPosition: 1, Kind: "playlist"}
	s := DownloadRelease(ctx, nil, p, []meta.Track{tr}, Config{Complete: true, NoAutoPrune: true, Files: Files{Prune: "auto"}}, func(RowEvent) {})
	if contains(p.calls, "prune") || len(s.Orphans) != 1 {
		t.Fatalf("calls %v orphans %v", p.calls, s.Orphans)
	}
}
