package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestWriteAtomicKeepsOldOnFailure(t *testing.T) {
	sleep = func(time.Duration) {}
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := WriteAtomic(p, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(p, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
	rename = func(string, string) error { return errors.New("boom") }
	defer func() { rename = os.Rename }()
	if err := WriteAtomic(p, []byte("newer")); err == nil {
		t.Fatal("expected error")
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("old content lost: %q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("temp file left: %v", ents)
	}
}

func TestWriteAtomicNoDir(t *testing.T) {
	if err := WriteAtomic(filepath.Join(t.TempDir(), "x", "a"), []byte("1")); err == nil {
		t.Fatal("expected error for a missing directory")
	}
}

func TestLong(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("uses Windows path rules")
	}
	short := `C:\Music\a.flac`
	if long(short, true) != short {
		t.Fatal("short path changed")
	}
	p := `C:\` + strings.Repeat("a", 250) + `\x.flac`
	if got := long(p, true); got != `\\?\`+p {
		t.Fatalf("got %q", got)
	}
	u := `\\srv\share\` + strings.Repeat("a", 250)
	if got := long(u, true); !strings.HasPrefix(got, `\\?\UNC\srv\share\`) {
		t.Fatalf("got %q", got)
	}
	if long(p, false) != p {
		t.Fatal("non-windows must be a no-op")
	}
	if long(`\\?\`+p, true) != `\\?\`+p {
		t.Fatal("already prefixed changed")
	}
}
