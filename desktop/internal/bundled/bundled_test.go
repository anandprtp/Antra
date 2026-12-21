package bundled

import (
	"os"
	"testing"
	"testing/fstest"
)

func TestPathUnpacksOnceByHash(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)   // os.UserCacheDir on Windows
	t.Setenv("XDG_CACHE_HOME", cache) // on Linux
	t.Setenv("HOME", cache)           // on macOS
	done = map[string]string{}
	fsys := fstest.MapFS{"bin/tool.exe": {Data: []byte("payload")}}

	p := path(fsys, "tool.exe")
	if p == "" {
		t.Fatal("not unpacked")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "payload" {
		t.Fatalf("unpacked %q, %v", b, err)
	}
	os.Remove(p)
	done = map[string]string{}
	if q := path(fsys, "tool.exe"); q != p {
		t.Fatalf("same bytes gave %q, want %q", q, p)
	}
	if b, _ := os.ReadFile(p); string(b) != "payload" {
		t.Fatal("deleted copy not rewritten")
	}
	done = map[string]string{}
	if q := path(fstest.MapFS{"bin/tool.exe": {Data: []byte("newer")}}, "tool.exe"); q == p || q == "" {
		t.Fatalf("new bytes reused %q", q)
	}
	if path(fstest.MapFS{}, "missing.exe") != "" {
		t.Fatal("missing file gave a path")
	}
}
