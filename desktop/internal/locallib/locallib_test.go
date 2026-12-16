package locallib

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

func cp(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const flac = "../tag/testdata/t.flac"

func tree(t *testing.T) string {
	root := t.TempDir()
	// album with disc folders, one file tagged with lyrics
	cp(t, flac, filepath.Join(root, "Band", "2019 - Big Album", "CD1", "01 - One.flac"))
	cp(t, flac, filepath.Join(root, "Band", "2019 - Big Album", "CD2", "01 - Two.flac"))
	lf := filepath.Join(root, "Band", "2019 - Big Album", "CD1", "02 - Lyr.flac")
	cp(t, flac, lf)
	if err := tag.Write(lf, tag.Fields{Title: "Lyr", Artists: []string{"Band"}, SyncedLyrics: "[00:05.00]second\n[00:01.00]first", Lyrics: "first\nsecond"}, tag.Options{}); err != nil {
		t.Fatal(err)
	}
	// release with a year in parentheses and a file with no tags, plus a cover
	put(t, filepath.Join(root, "Solo", "Single (2020)", "05 - Raw.flac"), "not a flac")
	put(t, filepath.Join(root, "Solo", "Single (2020)", "cover.jpg"), "jpg")
	put(t, filepath.Join(root, "Solo", "Single (2020)", "notes.txt"), "hi")
	// playlist folder
	cp(t, flac, filepath.Join(root, "Playlists", "Mix", "01 - A.flac"))
	// playlist .m3u8
	put(t, filepath.Join(root, "Road Trip.m3u8"), "#EXTM3U\nSolo/Single (2020)/05 - Raw.flac\n../outside.flac\nmissing.flac\n")
	return root
}

func TestScan(t *testing.T) {
	root := tree(t)
	x := NewIndex()
	rs, err := x.Scan(root, naming.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Release{}
	for _, r := range rs {
		by[r.Title] = r
	}
	if len(rs) != 4 {
		t.Fatalf("want 4 releases, got %+v", rs)
	}
	if a := by["Big Album"]; a.Kind != "album" || a.Artist != "Band" || a.Year != "2019" || a.Tracks != 3 {
		t.Errorf("disc-folder album: %+v", a)
	}
	if s := by["Single"]; s.Year != "2020" || s.Tracks != 1 || s.ArtID == "" {
		t.Errorf("single: %+v (txt ignored, cover found)", s)
	}
	if p := by["Mix"]; p.Kind != "playlist" || p.Tracks != 1 {
		t.Errorf("playlist folder: %+v", p)
	}
	if p := by["Road Trip"]; p.Kind != "playlist" || p.Tracks != 1 {
		t.Errorf("m3u8 playlist keeps only existing library audio: %+v", p)
	}
	ts, err := x.Tracks(root, by["Big Album"].ID)
	if err != nil || len(ts) != 3 {
		t.Fatalf("tracks: %v %+v", err, ts)
	}
	if ts[0].AudioID == "" || ts[0].AudioID == ts[1].AudioID {
		t.Errorf("audio ids: %+v", ts)
	}
	raw, _ := x.Tracks(root, by["Single"].ID)
	if len(raw) != 1 || raw[0].Title != "Raw" || raw[0].Track != 5 {
		t.Errorf("untagged file falls back to its name: %+v", raw)
	}
	var lyr LocalTrack
	for _, tr := range ts {
		if tr.Title == "Lyr" {
			lyr = tr
		}
	}
	if !lyr.HasLyrics || !lyr.HasSynced {
		t.Errorf("lyrics flags: %+v", lyr)
	}
	if _, err := x.Tracks(root, "deadbeef"); err == nil {
		t.Error("unknown release id must fail")
	}
}

func TestLyrics(t *testing.T) {
	root := tree(t)
	x := NewIndex()
	rs, _ := x.Scan(root, naming.Defaults())
	var tracks []LocalTrack
	for _, r := range rs {
		if r.Title == "Big Album" {
			tracks, _ = x.Tracks(root, r.ID)
		}
	}
	var lyr, plain LocalTrack
	for _, tr := range tracks {
		if tr.Title == "Lyr" {
			lyr = tr
		} else {
			plain = tr
		}
	}
	syn, pl, err := x.Lyrics(root, lyr.ID)
	if err != nil || len(syn) != 2 || syn[0].Text != "first" || syn[0].Ms != 1000 || syn[1].Ms != 5000 || pl != "" {
		t.Errorf("synced sorted: %v %+v %q", err, syn, pl)
	}
	syn, pl, err = x.Lyrics(root, plain.ID)
	if err != nil || len(syn) != 0 || pl != "" {
		t.Errorf("none: %v %+v %q", err, syn, pl)
	}
	// plain only
	pf := filepath.Join(root, "Band", "2019 - Big Album", "CD2", "01 - Two.flac")
	if err := tag.Write(pf, tag.Fields{Lyrics: "just words"}, tag.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Title == "Big Album" {
			tracks, _ = x.Tracks(root, r.ID)
		}
	}
	for _, tr := range tracks {
		if tr.Track == 1 && tr.Disc <= 1 && tr.HasLyrics && !tr.HasSynced {
			if _, pl, _ := x.Lyrics(root, tr.ID); pl != "just words" {
				t.Errorf("plain fallback: %q", pl)
			}
			return
		}
	}
	t.Error("no plain-lyrics track found")
}

func get(h http.Handler, path string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "http://wails.localhost"+path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// TestMediaConfinement: Review Focus 4.
func TestMediaConfinement(t *testing.T) {
	root := tree(t)
	x := NewIndex()
	rs, _ := x.Scan(root, naming.Defaults())
	var ts []LocalTrack
	var art string
	for _, r := range rs {
		switch r.Title {
		case "Big Album":
			ts, _ = x.Tracks(root, r.ID)
		case "Single":
			art = r.ArtID
		}
	}
	h := x.Media(func() string { return root })
	id := ts[0].AudioID
	if w := get(h, "/local/a/"+id, nil); w.Code != 200 {
		t.Fatalf("issued id must serve, got %d", w.Code)
	}
	if w := get(h, "/local/i/"+art, nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("art: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	for name, p := range map[string]string{
		"unknown id":        "/local/a/" + strings.Repeat("0", 32),
		"audio id as image": "/local/i/" + id,
		"image id as audio": "/local/a/" + art,
		"dot dot":           "/local/a/..",
		"dot dot path":      "/local/a/../../x",
		"encoded dots":      "/local/a/%2e%2e",
		"encoded slash":     "/local/a/" + id + "%2f..%2f..%2fx",
		"absolute":          "/local/a/" + filepath.ToSlash(filepath.Join(root, "Band")),
		"extra segment":     "/local/a/" + id + "/x",
		"short id":          "/local/a/abc",
		"other prefix":      "/media/a/" + id,
	} {
		if w := get(h, p, nil); w.Code != 404 {
			t.Errorf("%s: %s -> %d", name, p, w.Code)
		}
	}
	// the file replaced by a directory, by a text file's name, by a symlink
	p := filepath.Join(root, "Band", "2019 - Big Album", "CD1", "01 - One.flac")
	os.Remove(p)
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if w := get(h, "/local/a/"+id, nil); w.Code != 404 {
		t.Errorf("directory: %d", w.Code)
	}
	os.Remove(p)
	outside := filepath.Join(t.TempDir(), "secret.flac")
	put(t, outside, "secret")
	if err := os.Symlink(outside, p); err != nil {
		t.Logf("symlink not permitted here, symlink case skipped: %v", err)
	} else if w := get(h, "/local/a/"+id, nil); w.Code != 404 {
		t.Errorf("symlink: %d", w.Code)
	}
	// a txt file can never be served even if it had an id
	txt := filepath.Join(root, "Solo", "Single (2020)", "notes.txt")
	k := x.put("a", "Solo/Single (2020)/notes.txt", entry{rel: "Solo/Single (2020)/notes.txt"})
	_ = txt
	if w := get(h, "/local/a/"+k, nil); w.Code != 404 {
		t.Errorf("txt: %d", w.Code)
	}
	// a changed library root: old ids stop resolving
	other := t.TempDir()
	h2 := x.Media(func() string { return other })
	if w := get(h2, "/local/a/"+ts[1].AudioID, nil); w.Code != 404 {
		t.Errorf("other root: %d", w.Code)
	}
	// post is refused
	r := httptest.NewRequest("POST", "/local/a/"+ts[1].AudioID, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Errorf("POST: %d", w.Code)
	}
}

func TestMediaRange(t *testing.T) {
	root := t.TempDir()
	body := make([]byte, 1000)
	for i := range body {
		body[i] = byte(i)
	}
	f := filepath.Join(root, "A", "Alb", "01 - x.mp3")
	put(t, f, string(body))
	x := NewIndex()
	rs, _ := x.Scan(root, naming.Defaults())
	ts, _ := x.Tracks(root, rs[0].ID)
	h := x.Media(func() string { return root })
	w := get(h, "/local/a/"+ts[0].AudioID, map[string]string{"Range": "bytes=100-199"})
	b, _ := io.ReadAll(w.Body)
	if w.Code != 206 || len(b) != 100 || string(b) != string(body[100:200]) || w.Header().Get("Content-Range") != "bytes 100-199/1000" {
		t.Errorf("range: %d %d %q", w.Code, len(b), w.Header().Get("Content-Range"))
	}
	w = get(h, "/local/a/"+ts[0].AudioID, nil)
	b, _ = io.ReadAll(w.Body)
	if w.Code != 200 || len(b) != 1000 || w.Header().Get("Accept-Ranges") != "bytes" || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Errorf("whole: %d %d %v", w.Code, len(b), w.Header())
	}
}

// link makes dst point at target: a symlink, or on Windows a junction if symlinks are not permitted.
func link(t *testing.T, target, dst string, dir bool) bool {
	t.Helper()
	if err := os.Symlink(target, dst); err == nil {
		return true
	}
	if dir && os.PathSeparator == '\\' {
		if err := exec.Command("cmd", "/c", "mklink", "/J", dst, target).Run(); err == nil {
			return true
		}
	}
	return false
}

// TestMediaParentSwap: a parent directory swapped for a link to an outside directory after the scan.
func TestMediaParentSwap(t *testing.T) {
	root := tree(t)
	x := NewIndex()
	rs, _ := x.Scan(root, naming.Defaults())
	var ts []LocalTrack
	for _, r := range rs {
		if r.Title == "Big Album" {
			ts, _ = x.Tracks(root, r.ID)
		}
	}
	var id string
	for _, tr := range ts {
		if tr.Title == "One" {
			id = tr.AudioID
		}
	}
	h := x.Media(func() string { return root })
	if get(h, "/local/a/"+id, nil).Code != 200 {
		t.Fatal("baseline")
	}
	outside := t.TempDir()
	cp(t, flac, filepath.Join(outside, "01 - One.flac"))
	cd1 := filepath.Join(root, "Band", "2019 - Big Album", "CD1")
	if err := os.RemoveAll(cd1); err != nil {
		t.Fatal(err)
	}
	if !link(t, outside, cd1, true) {
		t.Skip("neither a symlink nor a junction can be made here")
	}
	if w := get(h, "/local/a/"+id, nil); w.Code != 404 {
		t.Errorf("swapped parent served: %d", w.Code)
	}
	if _, err := x.Path(root, id); err == nil {
		t.Error("Path must refuse a swapped parent")
	}
}

// TestMediaFileSwap: the file itself swapped for a symlink.
func TestMediaFileSwap(t *testing.T) {
	root := tree(t)
	x := NewIndex()
	rs, _ := x.Scan(root, naming.Defaults())
	ts, _ := x.Tracks(root, rs[0].ID)
	h := x.Media(func() string { return root })
	var p string
	for _, r := range rs {
		_ = r
	}
	p = filepath.Join(root, filepath.FromSlash(mustRelOf(x, ts[0].ID)))
	outside := filepath.Join(t.TempDir(), "s.flac")
	put(t, outside, "secret")
	os.Remove(p)
	if err := os.Symlink(outside, p); err != nil {
		t.Skipf("no symlink privilege: %v", err)
	}
	if w := get(h, "/local/a/"+ts[0].AudioID, nil); w.Code != 404 {
		t.Errorf("file symlink served: %d", w.Code)
	}
}

func mustRelOf(x *Index, id string) string { e, _ := x.get(id); return e.rel }
