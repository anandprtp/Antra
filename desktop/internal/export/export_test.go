package export

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func tr(title string) meta.Track {
	return meta.Track{Title: title, Artists: []string{"A & B", "C"}, Album: `Al"bum, <1>`, ISRC: "US1",
		DurationMs: 185000, TrackNumber: 2, SpotifyID: "sp1"}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCSV(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.csv")
	if err := Write(out, "csv", []Row{{Track: tr("Hi, you")}, {Track: tr("Two")}}, "L"); err != nil {
		t.Fatal(err)
	}
	s := read(t, out)
	if !strings.HasPrefix(s, "\xef\xbb\xbfTrack URI,Track Name,Album Name,Artist Name(s),Duration (ms),ISRC,Track Number\r\n") {
		t.Fatalf("header (empty columns must be left out): %q", s)
	}
	if !strings.Contains(s, `spotify:track:sp1,"Hi, you","Al""bum, <1>","A & B, C",185000,US1,2`+"\r\n") {
		t.Fatalf("row: %q", s)
	}
	if strings.Contains(s, "Explicit") {
		t.Fatal("unknown explicit must not make a column")
	}
	yes := true
	x := tr("X")
	x.Explicit = &yes
	_ = Write(out, "csv", []Row{{Track: x}}, "")
	if !strings.Contains(read(t, out), ",true") {
		t.Fatal("explicit missing")
	}
}

func TestM3U8(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "lib", "a.flac")
	os.MkdirAll(filepath.Dir(in), 0o755)
	os.WriteFile(in, []byte("x"), 0o644)
	other := filepath.Join(t.TempDir(), "o.flac")
	os.WriteFile(other, []byte("x"), 0o644)
	out := filepath.Join(dir, "p.m3u8")
	rows := []Row{{tr("In"), in}, {tr("Out"), other}, {tr("Gone"), filepath.Join(dir, "no.flac")}, {tr("Unsaved"), ""}}
	if err := Write(out, "m3u8", rows, "My list"); err != nil {
		t.Fatal(err)
	}
	s := read(t, out)
	abs, _ := filepath.Abs(other)
	want := "#EXTM3U\n#PLAYLIST:My list\n#EXTINF:185,A & B, C - In\nlib/a.flac\n#EXTINF:185,A & B, C - Out\n" + filepath.ToSlash(abs) + "\n"
	if s != want {
		t.Fatalf("got %q want %q", s, want)
	}
}

func TestXSPFEscapes(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.flac")
	os.WriteFile(f, []byte("x"), 0o644)
	x := tr("T <&> x")
	x.ArtURL = "https://e.com/a?b=1&c=2"
	out := filepath.Join(dir, "p.xspf")
	if err := Write(out, "xspf", []Row{{x, f}}, "A&B"); err != nil {
		t.Fatal(err)
	}
	s := read(t, out)
	for _, w := range []string{"<title>A&amp;B</title>", "<title>T &lt;&amp;&gt; x</title>", "<location>a.flac</location>",
		"<album>Al\"bum, &lt;1&gt;</album>", "<trackNum>2</trackNum>", "<duration>185000</duration>",
		"<identifier>isrc:US1</identifier>", "<image>https://e.com/a?b=1&amp;c=2</image>", "<info>spotify:track:sp1</info>"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %s in %s", w, s)
		}
	}
}

func TestJSONAndTXT(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "p.json")
	if err := Write(out, "json", []Row{{Track: tr("T")}}, "L"); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Generator  string
		Playlist   string
		TrackCount int `json:"track_count"`
		Tracks     []map[string]any
	}
	if err := json.Unmarshal([]byte(read(t, out)), &v); err != nil || v.Generator != "Antra" || v.TrackCount != 1 || v.Tracks[0]["upc"] != nil || v.Tracks[0]["title"] != "T" {
		t.Fatalf("%v %+v", err, v)
	}
	if !strings.Contains(read(t, out), `"Al\"bum, <1>"`) {
		t.Fatal("html must not be escaped")
	}
	txt := filepath.Join(dir, "p.txt")
	rows := make([]Row, 10)
	for i := range rows {
		rows[i] = Row{Track: tr("T")}
	}
	Write(txt, "txt", rows, "Ti")
	s := read(t, txt)
	if !strings.HasPrefix(s, "Ti\n==\n\n 1. A & B, C - T  [Al\"bum, <1>]  (3:05)\n") || !strings.HasSuffix(s, "\n10 tracks\n") {
		t.Fatalf("%q", s)
	}
}

func TestRefusals(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x")
	if Write(out, "pdf", []Row{{}}, "") == nil || Write(out, "csv", nil, "") == nil {
		t.Fatal("bad format or empty accepted")
	}
}
