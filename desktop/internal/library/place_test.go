package library

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/format"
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
	p, err := l.PartPath(tr, ".flac")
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
	if want := filepath.Join(root, RelPath(tr, ".flac")) + ".part"; p != want {
		t.Fatalf("%q != %q", p, want)
	}
	if _, ok := l.Exists(tr, ".flac"); ok {
		t.Fatal("exists before place")
	}
	final, err := l.Place(context.Background(), tr, p, ".flac")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal(".part remains")
	}
	if g, ok := l.Exists(tr, ".flac"); !ok || g != final {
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
	final, _ := l.Place(context.Background(), tr, p, ".flac")
	before, _ := os.ReadFile(final)
	p = part(t, l)
	if _, err := l.Place(context.Background(), tr, p, ".flac"); err == nil {
		t.Fatal("overwrote")
	}
	if after, _ := os.ReadFile(final); string(after) != string(before) {
		t.Fatal("final changed")
	}

	l2 := New(t.TempDir())
	p2, _ := l2.PartPath(tr, ".flac")
	os.MkdirAll(filepath.Dir(p2), 0o755)
	os.WriteFile(p2, []byte("not a flac at all"), 0o644)
	if _, err := l2.Place(context.Background(), tr, p2, ".flac"); err == nil {
		t.Fatal("tagged non-flac")
	}
	if _, ok := l2.Exists(tr, ".flac"); ok {
		t.Fatal("final exists after failure")
	}
}

func TestPlaceConcurrent(t *testing.T) {
	l := New(t.TempDir())
	var ps [2]string
	for i := range ps {
		p, _ := l.PartPath(tr, ".flac")
		p += string(rune('a' + i))
		b, _ := os.ReadFile("testdata/tiny.flac")
		os.WriteFile(p, b, 0o644)
		ps[i] = p
	}
	errs := make(chan error, 2)
	for _, p := range ps {
		go func(p string) { _, err := l.Place(context.Background(), tr, p, ".flac"); errs <- err }(p)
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
	if _, err := flac.ParseFile(filepath.Join(l.root, RelPath(tr, ".flac"))); err != nil {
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
	res, err := job.DownloadTrack(context.Background(), c, l, tk, job.Config{Format: format.FLAC16}, nil)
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
	final, err := l.Place(context.Background(), tr, part(t, l), ".flac")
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
		if _, ok := l.Exists(tr, ".flac"); ok {
			t.Error("final published before sync")
		}
		return old(tmp)
	}
	if _, err := l.Place(context.Background(), tr, p, ".flac"); err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestTidyRemovesOnlyEmptyFolders(t *testing.T) {
	root := t.TempDir()
	l := New(root)
	p := part(t, l)
	os.Remove(p)
	l.Tidy(tr)
	if _, err := os.Stat(filepath.Join(root, RelPath(tr, ".flac"))); err == nil {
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

func partBytes(t *testing.T, l *Library, ext string, body []byte) string {
	t.Helper()
	p, err := l.PartPath(tr, ext)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOtherFormats(t *testing.T) {
	bodies := map[string][]byte{
		".m4a":  []byte("\x00\x00\x00\x18ftypM4A xxxxxxxx"),
		".opus": []byte("OggSxxxxxxxxxxxx"),
		".mp3":  []byte("ID3\x04xxxxxxxxxxxx"),
	}
	root := t.TempDir()
	l := New(root)
	for ext, body := range bodies {
		if want := filepath.Join(RelPath(tr, ".flac")[:len(RelPath(tr, ".flac"))-5] + ext); RelPath(tr, ext) != want {
			t.Fatalf("%s: %q", ext, RelPath(tr, ext))
		}
		if _, ok := l.Exists(tr, ext); ok {
			t.Fatalf("%s exists early", ext)
		}
		final, err := l.Place(context.Background(), tr, partBytes(t, l, ext, body), ext)
		if err != nil {
			t.Fatalf("%s: %v", ext, err)
		}
		if g, ok := l.Exists(tr, ext); !ok || g != final {
			t.Fatalf("%s not exists", ext)
		}
	}
	if _, ok := l.Exists(tr, ".flac"); ok {
		t.Fatal("a .flac appeared from other formats")
	}
}

func TestExistsIsPerExtension(t *testing.T) {
	l := New(t.TempDir())
	if _, err := l.Place(context.Background(), tr, part(t, l), ".flac"); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Exists(tr, ".mp3"); ok {
		t.Fatal("a .flac must not make an MP3 job skip")
	}
}

func TestWrongBodyForExtension(t *testing.T) {
	l := New(t.TempDir())
	mp3 := []byte("ID3\x04xxxxxxxxxxxx")
	p := partBytes(t, l, ".m4a", mp3)
	if _, err := l.Place(context.Background(), tr, p, ".m4a"); err == nil {
		t.Fatal("MP3 named .m4a accepted")
	}
	if _, ok := l.Exists(tr, ".m4a"); ok {
		t.Fatal("final file exists")
	}
	p = partBytes(t, l, ".mp3", []byte("not audio"))
	if _, err := l.Place(context.Background(), tr, p, ".mp3"); err == nil {
		t.Fatal("tiny text body accepted")
	}
}

func TestOtherFormatNeverOverwrites(t *testing.T) {
	l := New(t.TempDir())
	body := []byte("ID3\x04xxxxxxxxxxxx")
	final, err := l.Place(context.Background(), tr, partBytes(t, l, ".mp3", body), ".mp3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Place(context.Background(), tr, partBytes(t, l, ".mp3", []byte("ID3\x04yyyyyyyyyyyy")), ".mp3"); err == nil {
		t.Fatal("overwrote")
	}
	if b, _ := os.ReadFile(final); string(b) != string(body) {
		t.Fatal("original changed")
	}
}

func TestBadExtension(t *testing.T) {
	l := New(t.TempDir())
	for _, ext := range []string{"", "flac", ".wav", "../x"} {
		if _, err := l.PartPath(tr, ext); err == nil {
			t.Fatalf("%q accepted", ext)
		}
		if _, ok := l.Exists(tr, ext); ok {
			t.Fatalf("%q exists", ext)
		}
	}
}
