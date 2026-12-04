package library

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/go-flac/flacvorbis"
	flac "github.com/go-flac/go-flac"
)

var _ job.Placer = (*Library)(nil)

var tr = meta.Track{Title: "Song", Version: "Live", Artist: "A", Artists: []string{"A", "B"}, Album: "Alb",
	AlbumArtist: "A", ISRC: "USABC1234567", ReleaseDate: "2004-01-02", Year: 2004, TrackNumber: 3, DiscNumber: 1}

func part(t *testing.T, l *Library) string {
	p, err := l.PartPath(tr)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	b, _ := os.ReadFile("testdata/tiny.flac")
	os.WriteFile(p, b, 0o644)
	return p
}

func TestPlace(t *testing.T) {
	root := t.TempDir()
	l := New(root)
	p := part(t, l)
	if want := filepath.Join(root, RelPath(tr)) + ".part"; p != want {
		t.Fatalf("%q != %q", p, want)
	}
	if _, ok := l.Exists(tr); ok {
		t.Fatal("exists before place")
	}
	final, err := l.Place(context.Background(), tr, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal(".part remains")
	}
	if g, ok := l.Exists(tr); !ok || g != final {
		t.Fatal("not exists")
	}
	f, err := flac.ParseFile(final)
	if err != nil {
		t.Fatal(err)
	}
	var vc *flacvorbis.MetaDataBlockVorbisComment
	for _, m := range f.Meta {
		if m.Type == flac.VorbisComment {
			vc, _ = flacvorbis.ParseFromMetaDataBlock(*m)
		}
	}
	if vc == nil {
		t.Fatal("no comments")
	}
	for k, want := range map[string][]string{"TITLE": {"Song"}, "VERSION": {"Live"}, "ARTIST": {"A", "B"},
		"ALBUM": {"Alb"}, "ALBUMARTIST": {"A"}, "TRACKNUMBER": {"3"}, "DISCNUMBER": {"1"},
		"DATE": {"2004-01-02"}, "ISRC": {"USABC1234567"}} {
		got, _ := vc.Get(k)
		if len(got) != len(want) || (len(got) > 0 && got[0] != want[0]) || (len(got) > 1 && got[1] != want[1]) {
			t.Errorf("%s = %v want %v", k, got, want)
		}
	}
}

func TestPlaceExistingAndBadFile(t *testing.T) {
	l := New(t.TempDir())
	p := part(t, l)
	final, _ := l.Place(context.Background(), tr, p)
	before, _ := os.ReadFile(final)
	p = part(t, l)
	if _, err := l.Place(context.Background(), tr, p); err == nil {
		t.Fatal("overwrote")
	}
	if after, _ := os.ReadFile(final); string(after) != string(before) {
		t.Fatal("final changed")
	}

	l2 := New(t.TempDir())
	p2, _ := l2.PartPath(tr)
	os.MkdirAll(filepath.Dir(p2), 0o755)
	os.WriteFile(p2, []byte("not a flac at all"), 0o644)
	if _, err := l2.Place(context.Background(), tr, p2); err == nil {
		t.Fatal("tagged non-flac")
	}
	if _, ok := l2.Exists(tr); ok {
		t.Fatal("final exists after failure")
	}
}

func TestPlaceConcurrent(t *testing.T) {
	l := New(t.TempDir())
	var ps [2]string
	for i := range ps {
		p, _ := l.PartPath(tr)
		p += string(rune('a' + i))
		b, _ := os.ReadFile("testdata/tiny.flac")
		os.WriteFile(p, b, 0o644)
		ps[i] = p
	}
	errs := make(chan error, 2)
	for _, p := range ps {
		go func(p string) { _, err := l.Place(context.Background(), tr, p); errs <- err }(p)
	}
	n := 0
	for range ps {
		if <-errs == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d succeeded", n)
	}
	if _, err := flac.ParseFile(filepath.Join(l.root, RelPath(tr))); err != nil {
		t.Fatal(err)
	}
	m, _ := filepath.Glob(filepath.Join(l.root, "*", "*", ".tag-*"))
	if len(m) != 0 {
		t.Fatal("temp left", m)
	}
}

func TestDownloadTrackFreshRoot(t *testing.T) {
	fk := freelanetest.New(t)
	dir := t.TempDir()
	k, _, _ := devicekey.LoadOrCreate(dir)
	c := freelane.New(fk.URL, k, freelane.NewStore(dir))
	if err := c.Activate(context.Background(), freelanetest.GoodAT, "pc"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile("testdata/tiny.flac")
	fk.Stream("deezer", "111", b, "audio/flac")
	l := New(filepath.Join(t.TempDir(), "fresh", "root"))
	tk := meta.Track{Title: "T", Artist: "A", Album: "B", ISRC: "USUM72401994", DeezerID: "111", TrackNumber: 1}
	res, err := job.DownloadTrack(context.Background(), c, l, tk, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(res.Path); err != nil {
		t.Fatal(err)
	}
}

func TestPlaceMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	l := New(t.TempDir())
	final, err := l.Place(context.Background(), tr, part(t, l))
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(final); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
}

func TestPlaceSyncsBeforePublishAndPartRemoval(t *testing.T) {
	root := t.TempDir()
	l := New(root)
	p := part(t, l)
	old := syncPath
	defer func() { syncPath = old }()
	calls := 0
	syncPath = func(tmp string) error {
		calls++
		if _, err := os.Stat(p); err != nil {
			t.Error(".part gone before sync")
		}
		if _, ok := l.Exists(tr); ok {
			t.Error("final published before sync")
		}
		return old(tmp)
	}
	if _, err := l.Place(context.Background(), tr, p); err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestTidyRemovesOnlyEmptyFolders(t *testing.T) {
	root := t.TempDir()
	l := New(root)
	p := part(t, l)
	os.Remove(p)
	l.Tidy(tr)
	if _, err := os.Stat(filepath.Join(root, RelPath(tr))); err == nil {
		t.Fatal("unreachable")
	}
	if es, _ := os.ReadDir(root); len(es) != 0 {
		t.Fatalf("empty folders left: %v", es)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("root removed")
	}
	p = part(t, l) // folder with a file in it stays
	l.Tidy(tr)
	if _, err := os.Stat(p); err != nil {
		t.Fatal("non-empty folder removed")
	}
}
