package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/export"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/orphans"
)

type fakeExp struct{ rows []export.Row }

func (f fakeExp) ExportRows(id string) ([]export.Row, string, error) { return f.rows, "My: List", nil }

func TestExportTracklist(t *testing.T) {
	dir := t.TempDir()
	a := &App{exports: fakeExp{[]export.Row{{Track: meta.Track{Title: "T", Artist: "A"}}}}}
	var gotName string
	a.saveFile = func(_, name string) (string, error) { gotName = name; return filepath.Join(dir, name), nil }
	base, err := a.ExportTracklist("j", "csv")
	if err != nil || base != "My_ List.csv" || gotName != base {
		t.Fatalf("%q %q %v", base, gotName, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, base)); !strings.Contains(string(b), "Track Name") {
		t.Fatal("not written")
	}
	a.saveFile = func(string, string) (string, error) { return "", nil } // cancelled
	if base, err := a.ExportTracklist("j", "json"); base != "" || err != nil {
		t.Fatal("cancel must be silent")
	}
	if _, err := a.ExportTracklist("j", "pdf"); err == nil {
		t.Fatal("bad format")
	}
	if _, err := (&App{}).ExportTracklist("j", "csv"); err == nil {
		t.Fatal("no source")
	}
}

func TestOpenExternal(t *testing.T) {
	a := &App{}
	var opened []string
	a.openURL = func(u string) { opened = append(opened, u) }
	for _, bad := range []string{"http://x.com", "file:///c:/x", "javascript:alert(1)", "https://u:p@x.com", "https://x.com/a b"} {
		if a.OpenExternal(bad) == nil {
			t.Errorf("opened %q", bad)
		}
	}
	if err := a.OpenExternal("https://www.patreon.com/antra"); err != nil || len(opened) != 1 {
		t.Fatal(err, opened)
	}
}

func TestDeleteOrphansUsesLibrary(t *testing.T) {
	var root, f string
	r := newRig(t)
	a := r.a
	root = r.setLib(t)
	f = filepath.Join(root, "x.flac")
	os.WriteFile(f, []byte("x"), 0o644)
	id := orphans.Register([]string{f})
	if n, err := a.DeleteOrphans(id); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	id = orphans.Register([]string{f})
	a.DismissOrphans(id)
	if _, err := a.DeleteOrphans(id); err == nil {
		t.Fatal("dismissed set deleted")
	}
}
