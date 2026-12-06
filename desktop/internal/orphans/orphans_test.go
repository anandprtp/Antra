package orphans

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestDeleteConfines(t *testing.T) {
	root := t.TempDir()
	out := t.TempDir()
	in := write(t, filepath.Join(root, "pl", "old.flac"))
	text := write(t, filepath.Join(root, "pl", "notes.txt"))
	outside := write(t, filepath.Join(out, "x.flac"))
	sibling := write(t, root+"-other/x.flac")
	t.Cleanup(func() { os.RemoveAll(root + "-other") })
	id := Register([]string{in, text, outside, sibling, filepath.Join(root, "pl"), filepath.Join(root, "missing.flac")})
	n, err := Delete(id, root)
	if n != 1 || err == nil {
		t.Fatalf("deleted %d err %v", n, err)
	}
	if exists(in) || !exists(text) || !exists(outside) || !exists(sibling) {
		t.Fatal("wrong files removed")
	}
}

func TestDeleteRefusesSymlink(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	target := write(t, filepath.Join(out, "real.flac"))
	link := filepath.Join(root, "link.flac")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks not available: ", err)
	}
	n, _ := Delete(Register([]string{link}), root)
	if n != 0 || !exists(target) {
		t.Fatal("followed a symlink")
	}
}

func TestSingleUseAndDismiss(t *testing.T) {
	root := t.TempDir()
	p := write(t, filepath.Join(root, "a.mp3"))
	id := Register([]string{p})
	if n, err := Delete(id, root); n != 1 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := Delete(id, root); err != ErrGone {
		t.Fatalf("second delete: %v", err)
	}
	q := write(t, filepath.Join(root, "b.mp3"))
	id = Register([]string{q})
	Dismiss(id)
	if _, err := Delete(id, root); err != ErrGone || !exists(q) {
		t.Fatal("dismissed set still usable")
	}
	if Register(nil) != "" {
		t.Fatal("empty list got an id")
	}
	if _, err := Delete("nope", root); err != ErrGone {
		t.Fatal("unknown id")
	}
	id = Register([]string{q})
	if _, err := Delete(id, ""); err == nil {
		t.Fatal("empty root accepted")
	}
}

func TestKeepBound(t *testing.T) {
	first := Register([]string{"a.flac"})
	for i := 0; i < keep; i++ {
		Register([]string{"b.flac"})
	}
	if _, ok := take(first); ok {
		t.Fatal("oldest set not dropped")
	}
}
