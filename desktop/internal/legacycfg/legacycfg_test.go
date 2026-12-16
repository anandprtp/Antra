package legacycfg

import (
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\L`, "HOME": "/h"}
	g := func(k string) string { return env[k] }
	for goos, want := range map[string]string{
		"windows": filepath.Join(`C:\L`, "Antra"),
		"darwin":  filepath.Join("/h", "Library", "Application Support", "Antra"),
		"linux":   filepath.Join("/h", ".local", "share", "Antra"),
	} {
		if got := Dir(goos, g); got != want {
			t.Errorf("%s: %q want %q", goos, got, want)
		}
	}
	if Dir("windows", func(string) string { return "" }) != "" {
		t.Error("empty env must not give a relative dir")
	}
}
