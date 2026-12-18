package browserlogin

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
	old := time.Now().Add(-2 * time.Hour)
	for _, d := range append(append([]string{}, stale...), keep...) {
		os.Chtimes(filepath.Join(tmp, d), old, old)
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

// TestSweepStaleKeepsLiveLogin: a second app instance must not delete the sign-in profile of a login
// running in the first. A profile younger than staleAge is kept; the same name made old is removed.
func TestSweepStaleKeepsLiveLogin(t *testing.T) {
	for _, tmp := range []string{t.TempDir(), filepath.Join(t.TempDir(), "a[b]")} { // a "[" in the temp path must not stop the sweep
		sweepCase(t, tmp)
	}
}

func sweepCase(t *testing.T, tmp string) {
	t.Helper()
	live := filepath.Join(tmp, "antra_chrome_login_live")
	dead := filepath.Join(tmp, "antra_edge_login_dead")
	for _, d := range []string{live, dead} {
		if err := os.MkdirAll(filepath.Join(d, "Default"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-staleAge - time.Minute)
	os.Chtimes(dead, old, old)

	SweepStale(tmp)

	if _, err := os.Lstat(live); err != nil {
		t.Error("removed the profile of a login that may still be running in another instance")
	}
	if _, err := os.Lstat(dead); err == nil {
		t.Error("left an old profile behind")
	}
}
