package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWireSeams: a Wails file drop reaches the analyzer, and a Downloaded Music id opens in it (Task 13 wiring).
func TestWireSeams(t *testing.T) {
	r := newRig(t)
	lib := r.setLib(t)
	b, err := os.ReadFile("internal/tag/testdata/t.flac")
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(lib, "Band", "2019 - Album", "01 - One.flac")
	os.MkdirAll(filepath.Dir(f), 0o755)
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	old := onFileDrop
	t.Cleanup(func() { onFileDrop = old })
	onFileDrop = nil
	r.a.wire()

	if onFileDrop == nil {
		t.Fatal("file drop not wired")
	}
	onFileDrop([]string{f, filepath.Join(lib, "notes.txt")})
	if d := r.a.AnalyzerDropped(); len(d) != 1 || d[0].Name != "01 - One.flac" {
		t.Fatalf("dropped: %+v", d)
	}

	rels := r.a.LocalLibrary()
	if len(rels) != 1 {
		t.Fatalf("releases: %+v", rels)
	}
	ts := r.a.LocalRelease(rels[0].ID)
	if len(ts) != 1 {
		t.Fatalf("tracks: %+v", ts)
	}
	if got := r.a.AnalyzerLocal(ts[0].AudioID); got.Name != "01 - One.flac" || got.ID == "" {
		t.Fatalf("local: %+v", got)
	}
	if got := r.a.AnalyzerLocal(rels[0].ID); got.ID != "" { // a release (a folder) is not a file
		t.Fatalf("release id opened: %+v", got)
	}
}
