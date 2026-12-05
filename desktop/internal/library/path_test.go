package library

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestRelPath(t *testing.T) {
	tr := meta.Track{Title: "Song", Artist: "A", Album: "Alb", Year: 2004, TrackNumber: 3}
	if g, w := RelPath(tr, ".flac"), filepath.Join("A", "2004 - Alb", "03 - Song.flac"); g != w {
		t.Fatalf("%q != %q", g, w)
	}
	tr.Year = 0
	tr.ReleaseDate = "1999-05-01"
	if g := RelPath(tr, ".flac"); !strings.Contains(g, "1999 - Alb") {
		t.Fatal(g)
	}
	tr.ReleaseDate = ""
	if g, w := RelPath(tr, ".flac"), filepath.Join("A", "Alb", "03 - Song.flac"); g != w {
		t.Fatalf("%q != %q", g, w)
	}
	tr.Album = ""
	if g, w := RelPath(tr, ".flac"), filepath.Join("A", "Singles", "03 - Song.flac"); g != w {
		t.Fatalf("%q != %q", g, w)
	}
	tr.AlbumArtist = "VA"
	if g := RelPath(tr, ".flac"); !strings.HasPrefix(g, "VA") {
		t.Fatal(g)
	}
}

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		`a<b>c:d"e/f\g|h?i*j`: "a_b_c_d_e_f_g_h_i_j",
		"x\x01y":              "x_y",
		"name. . ":            "name",
		"CON":                 "CON_",
		"CON.x":               "CON_.x",
		"a..b":                "a_b",
		"COM¹":                "COM¹_",
		"lpt9":                "lpt9_",
		"CONIN$":              "CONIN$_",
		"Conout$.txt":         "Conout$_.txt",
		"nul":                 "nul_",
		"COM1":                "COM1_",
		"":                    "_",
		"..":                  "_",
	}
	for in, want := range cases {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q)=%q want %q", in, got, want)
		}
	}
	long := strings.Repeat("é", 100) // 200 bytes
	g := Sanitize(long)
	if len(g) > 120 || !utf8.ValidString(g) {
		t.Fatalf("len %d valid %v", len(g), utf8.ValidString(g))
	}
}

func TestRelPathStaysInside(t *testing.T) {
	for _, title := range []string{"..", "../../x", `..\..\x`} {
		p := RelPath(meta.Track{Title: title, Artist: "..", Album: ".."}, ".flac")
		if strings.Contains(p, "..") || filepath.IsAbs(p) {
			t.Fatalf("%q -> %q", title, p)
		}
	}
}

func TestDiscPaths(t *testing.T) {
	a := meta.Track{Title: "T", Artist: "A", Album: "B", TrackNumber: 1, DiscNumber: 1}
	b := a
	b.DiscNumber = 2
	if RelPath(a, ".flac") == RelPath(b, ".flac") || !strings.HasSuffix(RelPath(b, ".flac"), "2-01 - T.flac") || !strings.HasSuffix(RelPath(a, ".flac"), "01 - T.flac") {
		t.Fatal(RelPath(a, ".flac"), RelPath(b, ".flac"))
	}
}
