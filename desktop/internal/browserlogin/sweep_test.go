package browserlogin

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSweepStale (M1): leftover sign-in profiles from a quit mid login are removed at the next start;
// nothing else in the temp folder is touched, and a link is never followed out of it.
func TestSweepStale(t *testing.T) {
	tmp, outside := t.TempDir(), t.TempDir()
	mk := func(p string) {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stale := []string{"antra_chrome_login_123", "antra_edge_login_9", "antra_browser_login_x"}
	for _, d := range stale {
		mk(filepath.Join(tmp, d, "Default"))
		os.WriteFile(filepath.Join(tmp, d, "Default", "Cookies"), []byte("fake"), 0o600)
	}
	keep := []string{"antra-preview-1", "antra_chrome_logins", "other_login_1", "antra_login_1"}
	for _, d := range keep {
		mk(filepath.Join(tmp, d))
	}
	os.WriteFile(filepath.Join(tmp, "antra_chrome_login_file"), []byte("not a dir"), 0o600)
	sentinel := filepath.Join(outside, "keep.txt")
	os.WriteFile(sentinel, []byte("x"), 0o600)
	link := filepath.Join(tmp, "antra_chrome_login_link")
	hasLink := os.Symlink(outside, link) == nil // needs a privilege on Windows; skipped there without it

	SweepStale(tmp)

	for _, d := range stale {
		if _, err := os.Lstat(filepath.Join(tmp, d)); err == nil {
			t.Errorf("%s left behind", d)
		}
	}
	for _, d := range append(keep, "antra_chrome_login_file") {
		if _, err := os.Lstat(filepath.Join(tmp, d)); err != nil {
			t.Errorf("%s removed: %v", d, err)
		}
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Error("followed a link out of the temp folder")
	}
	if hasLink {
		if _, err := os.Lstat(link); err != nil {
			t.Error("removed a link (only real folders are swept)")
		}
	}
}
