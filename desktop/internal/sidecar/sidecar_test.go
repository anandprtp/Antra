package sidecar

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var when = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func bptr(b bool) *bool { return &b }

// touch creates empty files and returns the dir.
func touch(t *testing.T, dir string, names ...string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), dir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(d, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name+".golden"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from golden:\n--- got\n%q\n--- want\n%q", name, got, want)
	}
}

func byExt(files []File, ext string) []File {
	var o []File
	for _, f := range files {
		if strings.HasSuffix(f.Path, ext) {
			o = append(o, f)
		}
	}
	return o
}

func albumTrack(title string, artists []string, no, discNo int) meta.Track {
	return meta.Track{Title: title, Artists: artists, Album: "Album", AlbumArtist: "Artist", TrackNumber: no, DiscNumber: discNo,
		Year: 2020, Genres: []string{"Rock", "Pop"}, Label: "Lab", UPC: "123", ReleaseDate: "2020-05-01", Kind: "album", TrackTotal: 3, DiscTotal: 1}
}

func TestCueNfoJsonBytes(t *testing.T) {
	d := touch(t, "Album Dir", "01 - Intro.flac", "02 - Two.flac", "05 - Five.m4a")
	t1 := albumTrack("Intro", []string{"Artist"}, 1, 1)
	t1.ISRC, t1.Explicit, t1.Composer = "USABC1234567", bptr(true), "C"
	t2 := albumTrack(`Two "Q"`, []string{"Artist", "Guest"}, 2, 1)
	t2.Explicit = bptr(false)
	t3 := albumTrack("Five", []string{"Artist"}, 5, 1)
	t3.ISRC = "us-abc-12-34567"
	files := Plan([]Entry{
		{t1, filepath.Join(d, "01 - Intro.flac"), 61000},
		{t2, filepath.Join(d, "02 - Two.flac"), 200000},
		{t3, filepath.Join(d, "05 - Five.m4a"), 180500},
	}, true, true, true, "FLAC 24-bit", when)
	if len(files) != 3 {
		t.Fatalf("want 3 files, got %d", len(files))
	}
	golden(t, "a.cue", byExt(files, ".cue")[0].Data)
	golden(t, "a.nfo", byExt(files, ".nfo")[0].Data)
	golden(t, "a.json", byExt(files, ".json")[0].Data)
	if filepath.Base(files[0].Path) != "Album Dir.cue" {
		t.Errorf("name %q", files[0].Path)
	}

	// multi-disc: nfo qualifies track numbers, one cue per disc
	d = touch(t, "B Dir", "101.flac", "201.flac")
	c := func(title string, disc int) meta.Track {
		x := albumTrack(title, []string{"Artist"}, 1, disc)
		x.TrackTotal, x.DiscTotal = 2, 2
		return x
	}
	files = Plan([]Entry{
		{c("D1", 1), filepath.Join(d, "101.flac"), 3500000},
		{c("D2", 2), filepath.Join(d, "201.flac"), 500},
	}, true, true, true, "", when)
	golden(t, "b.nfo", byExt(files, ".nfo")[0].Data)
	golden(t, "b.json", byExt(files, ".json")[0].Data)
	cues := byExt(files, ".cue")
	if len(cues) != 2 || filepath.Base(cues[1].Path) != "B Dir (Disc 2).cue" {
		t.Fatalf("cues: %v", cues)
	}
	golden(t, "b.disc2.cue", cues[1].Data)
}

func TestEmptyFieldsGolden(t *testing.T) {
	d := touch(t, "C Dir", "c.flac")
	files := Plan([]Entry{{meta.Track{}, filepath.Join(d, "c.flac"), 0}}, true, true, true, "", when)
	if len(files) != 3 {
		t.Fatalf("got %d files", len(files))
	}
	golden(t, "c.cue", byExt(files, ".cue")[0].Data)
	golden(t, "c.nfo", byExt(files, ".nfo")[0].Data)
	golden(t, "c.json", byExt(files, ".json")[0].Data)
}

func cueOf(t *testing.T, nos []int, albumTracks bool) string {
	t.Helper()
	names := make([]string, len(nos))
	for i := range nos {
		names[i] = fmt.Sprintf("f%03d.flac", i)
	}
	d := touch(t, "D", names...)
	var es []Entry
	for i, n := range nos {
		tr := albumTrack(fmt.Sprintf("T%d", i), []string{"A"}, n, 1)
		es = append(es, Entry{Track: tr, Path: filepath.Join(d, names[i])})
	}
	f := Plan(es, true, false, false, "", when)
	if len(f) != 1 {
		t.Fatalf("got %d files", len(f))
	}
	return string(f[0].Data)
}

func TestCueNumbering(t *testing.T) {
	got := cueOf(t, []int{1, 2, 5}, true)
	for _, w := range []string{"TRACK 01 AUDIO", "TRACK 02 AUDIO", "TRACK 05 AUDIO"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s", w)
		}
	}
	got = cueOf(t, []int{1, 1, 1}, false)
	for _, w := range []string{"TRACK 01 AUDIO", "TRACK 02 AUDIO", "TRACK 03 AUDIO"} {
		if !strings.Contains(got, w) {
			t.Errorf("playlist: missing %s", w)
		}
	}
	nos := make([]int, 100)
	for i := range nos {
		nos[i] = 1
	}
	got = cueOf(t, nos, false)
	if !strings.Contains(got, "REM TRUNCATED 1 more tracks") || strings.Contains(got, "TRACK 100") {
		t.Errorf("no truncation line:\n%s", got[len(got)-200:])
	}
}

func TestCoverageRule(t *testing.T) {
	d := touch(t, "Album", "1.flac", "2.flac", "3.flac")
	es := []Entry{{Track: albumTrack("a", nil, 1, 1), Path: filepath.Join(d, "1.flac")}, {Track: albumTrack("b", nil, 2, 1), Path: filepath.Join(d, "2.flac")}}
	if f := Plan(es, true, true, true, "", when); len(f) != 0 {
		t.Fatalf("partial folder wrote %d files", len(f))
	}
	es = append(es, Entry{Track: albumTrack("c", nil, 3, 1), Path: filepath.Join(d, "3.flac")})
	if f := Plan(es, true, true, true, "", when); len(f) != 3 {
		t.Fatalf("full folder: %d files", len(f))
	}
	// the same file listed twice must not count twice
	es = es[:2]
	es = append(es, es[0])
	if f := Plan(es, false, true, false, "", when); len(f) != 0 {
		t.Fatal("duplicate path inflated coverage")
	}
	if f := Plan(es, false, false, false, "", when); f != nil {
		t.Fatal("nothing requested must plan nothing")
	}
}

func TestWriteReportsFailuresOnly(t *testing.T) {
	d := t.TempDir()
	errs := Write([]File{{filepath.Join(d, "ok.nfo"), []byte("x")}, {filepath.Join(d, "nodir", "bad.nfo"), []byte("x")}})
	if len(errs) != 1 {
		t.Fatalf("errs: %v", errs)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "ok.nfo")); string(b) != "x" {
		t.Fatal("good file not written")
	}
}

func TestSafe(t *testing.T) {
	for in, want := range map[string]string{"": "Untitled", "..": "Untitled", "a:b": "a -b", `a/b*c`: "abc", " .x. ": "x"} {
		if got := safe(in); got != want {
			t.Errorf("safe(%q)=%q want %q", in, got, want)
		}
	}
}
