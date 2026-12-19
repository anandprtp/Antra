package naming

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

type vTrack struct {
	Title         string   `json:"title"`
	Artist        string   `json:"artist"`
	Artists       []string `json:"artists"`
	Album         string   `json:"album"`
	AlbumArtist   string   `json:"album_artist"`
	Year          int      `json:"year"`
	ReleaseDate   string   `json:"release_date"`
	TrackNumber   int      `json:"track_number"`
	DiscNumber    int      `json:"disc_number"`
	DiscTotal     int      `json:"disc_total"`
	TrackTotal    int      `json:"track_total"`
	Genres        []string `json:"genres"`
	Composer      string   `json:"composer"`
	ISRC          string   `json:"isrc"`
	UPC           string   `json:"upc"`
	Label         string   `json:"label"`
	Explicit      *bool    `json:"explicit"`
	AlbumID       string   `json:"album_id"`
	SpotifyID     string   `json:"spotify_id"`
	DeezerID      string   `json:"deezer_id"`
	Source        string   `json:"source"`
	Kind          string   `json:"kind"`
	PlaylistName  string   `json:"playlist_name"`
	PlaylistOwner string   `json:"playlist_owner"`
	PlaylistPos   int      `json:"playlist_position"`
}

func (v vTrack) track() meta.Track {
	return meta.Track{Title: v.Title, Artist: v.Artist, Artists: v.Artists, Album: v.Album,
		AlbumArtist: v.AlbumArtist, Year: v.Year, ReleaseDate: v.ReleaseDate, TrackNumber: v.TrackNumber,
		DiscNumber: v.DiscNumber, DiscTotal: v.DiscTotal, TrackTotal: v.TrackTotal, Genres: v.Genres,
		Composer: v.Composer, ISRC: v.ISRC, UPC: v.UPC, Label: v.Label, Explicit: v.Explicit,
		AlbumID: v.AlbumID, SpotifyID: v.SpotifyID, DeezerID: v.DeezerID, Source: v.Source, Kind: v.Kind,
		PlaylistName: v.PlaylistName, PlaylistOwner: v.PlaylistOwner, PlaylistPosition: v.PlaylistPos}
}

type vector struct {
	Name  string          `json:"name"`
	Op    string          `json:"op"`
	Track vTrack          `json:"track"`
	Prefs json.RawMessage `json:"prefs"`
	Out   struct {
		Ext  string `json:"ext"`
		Bits int    `json:"bits"`
		Rate int    `json:"rate"`
		Kbps int    `json:"kbps"`
	} `json:"out"`
	Expect json.RawMessage `json:"expect"`
}

func TestVectorsMatchPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []vector
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatal(err)
	}
	if len(vs) < 60 {
		t.Fatalf("only %d vectors", len(vs))
	}
	for _, v := range vs {
		t.Run(v.Name, func(t *testing.T) {
			p := Defaults()
			if err := json.Unmarshal(v.Prefs, &p); err != nil {
				t.Fatal(err)
			}
			p.RunDate = "2026-12-06"
			tr := v.Track.track()
			o := Output{Ext: v.Out.Ext, Bits: v.Out.Bits, Rate: v.Out.Rate, Kbps: v.Out.Kbps}
			var got any
			switch v.Op {
			case "context":
				got = Context(tr, p, o)
			case "track_stem":
				got = TrackStem(tr, p, o)
			case "single_stem":
				got = SingleStem(tr, p, o)
			case "playlist_stem":
				got = PlaylistStem(tr, p, o)
			case "disc":
				got = DiscFolder(tr, p)
			case "folder":
				f := FolderPath(tr, p, o)
				if f == nil {
					f = []string{}
				}
				got = f
			case "transform":
				ti, a, aa := Transform(tr, p)
				if a == nil {
					a = []string{}
				}
				if aa == nil {
					aa = []string{}
				}
				got = map[string]any{"title": ti, "artists": a, "album_artists": aa}
			default:
				t.Fatalf("op %q", v.Op)
			}
			b, _ := json.Marshal(got) // compare as JSON values: Python lists are []any
			var g, w any
			_ = json.Unmarshal(b, &g)
			if err := json.Unmarshal(v.Expect, &w); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("got  %s want %s", b, v.Expect)
			}
		})
	}
}

func TestSanitizeHostile(t *testing.T) {
	eq := func(in, repl string, max int, want string) {
		t.Helper()
		if got := SanitizeSegment(in, repl, max); got != want {
			t.Errorf("SanitizeSegment(%q,%q) = %q, want %q", in, repl, got, want)
		}
	}
	eq("???", "_", 180, "___")
	eq("???", "", 180, "Unknown")
	eq("...", "_", 180, "Unknown")
	eq("CON", "_", 180, "CON_")
	eq("com1", "_", 180, "com1_")
	eq("NUL.txt", "_", 180, "NUL_.txt")
	long := SanitizeSegment(strings.Repeat("é", 400), "_", 180)
	if len(long) > 180 || len(long) < 178 || !strings.HasPrefix(long, "é") || strings.ContainsRune(long, '�') {
		t.Errorf("bad cut: %d bytes", len(long))
	}
	if g := SanitizeSegment(strings.Repeat("a", 400), "_", 120); len(g) != 120 {
		t.Errorf("segment cut %d", len(g))
	}
	for _, in := range []string{"..", " .. ", "../..", `..\..`, "a/b", `a\b`, "/", "a..b", "\x00"} {
		for _, repl := range []string{"_", "", "-"} {
			g := SanitizeSegment(in, repl, 120)
			if g == ".." || g == "" || strings.ContainsAny(g, `/\`) {
				t.Errorf("SanitizeSegment(%q,%q) = %q", in, repl, g)
			}
		}
	}
	// A hostile replacement cannot bring separators back.
	p := Normalize(Prefs{IllegalCharacterReplacement: "/"})
	if p.IllegalCharacterReplacement != "_" {
		t.Errorf("replacement %q", p.IllegalCharacterReplacement)
	}
	// Whole paths from hostile metadata stay inside the library.
	tr := meta.Track{Title: "..", Album: "../../etc", AlbumArtist: "CON", Year: 2000}
	for _, s := range FolderPath(tr, Defaults(), Output{}) {
		if s == ".." || s == "" || strings.ContainsAny(s, `/\`) {
			t.Errorf("bad folder segment %q", s)
		}
	}
	if s := TrackStem(tr, Defaults(), Output{}); s == ".." || s == "" {
		t.Errorf("bad stem %q", s)
	}
}

func TestNormalizeDefaults(t *testing.T) {
	d := Defaults()
	if d.IllegalCharacterReplacement != "_" || d.WhitespaceHandling != "preserve" || d.MultiDiscHandling != "prefix" ||
		d.TrackNumberPadding != 2 || !d.RemoveDuplicateArtists || !d.AlbumVariousArtists {
		t.Errorf("defaults %+v", d)
	}
	n := func(f func(*Prefs)) Prefs { p := Defaults(); f(&p); return Normalize(p) }
	if n(func(p *Prefs) { p.WhitespaceHandling = "keep" }).WhitespaceHandling != "preserve" {
		t.Error("keep")
	}
	if n(func(p *Prefs) { p.WhitespaceHandling = "hyphen" }).WhitespaceHandling != "dash" {
		t.Error("hyphen")
	}
	if n(func(p *Prefs) { p.MultiDiscHandling = "" }).MultiDiscHandling != "prefix" {
		t.Error("multi disc empty")
	}
	if n(func(p *Prefs) { p.MultiDiscHandling = "bogus" }).MultiDiscHandling != "prefix" {
		t.Error("multi disc bogus")
	}
	if n(func(p *Prefs) { p.FilenameConflictBehavior = "wat" }).FilenameConflictBehavior != "skip" {
		t.Error("conflict unknown")
	}
	for in, want := range map[string]string{"rename": "append_counter", "keep_both": "append_counter",
		"tags_only": "tag_only", "retag": "tag_only", "Overwrite": "overwrite"} {
		if g := n(func(p *Prefs) { p.FilenameConflictBehavior = in }).FilenameConflictBehavior; g != want {
			t.Errorf("%s -> %s", in, g)
		}
	}
	if n(func(p *Prefs) { p.IllegalCharacterReplacement = "" }).IllegalCharacterReplacement != "" {
		t.Error("explicit empty replacement must stay strip")
	}
	if n(func(p *Prefs) { p.TrackNumberPadding = 0 }).TrackNumberPadding != 2 || n(func(p *Prefs) { p.TitleCasing = "x" }).TitleCasing != "nothing" {
		t.Error("clamps")
	}
	var q Prefs // a settings.json with missing keys keeps the defaults
	if err := json.Unmarshal([]byte(`{"track_number_padding":3}`), &q); err != nil || q.AlbumTrackFilenameTemplate != "{track} - {title}" || q.TrackNumberPadding != 3 {
		t.Errorf("unmarshal %+v %v", q, err)
	}
}

func TestPlaylistStemIgnoresDisc(t *testing.T) {
	tr := meta.Track{Title: "Song", DiscNumber: 2, DiscTotal: 2, TrackNumber: 3, PlaylistName: "P", PlaylistPosition: 7}
	if got := PlaylistStem(tr, Defaults(), Output{}); got != "07 - Song" {
		t.Errorf("got %q", got)
	}
	if got := TrackStem(tr, Defaults(), Output{}); got != "2-03 - Song" {
		t.Errorf("album stem still has the disc prefix: %q", got)
	}
}

func TestPlaylistStemNoDiscInAnyMode(t *testing.T) {
	tr := meta.Track{Title: "Song", DiscNumber: 2, DiscTotal: 2, TrackNumber: 3, PlaylistName: "P", PlaylistPosition: 7}
	for _, m := range []string{"prefix", "dash", "track_only", "offset", "folder"} {
		p := Defaults()
		p.MultiDiscHandling = m
		if got := PlaylistStem(tr, p, Output{}); got != "07 - Song" {
			t.Errorf("%s: %q", m, got)
		}
	}
}

func TestPrefsWrongTypesKeepDefaults(t *testing.T) {
	var p Prefs
	err := json.Unmarshal([]byte(`{"track_number_padding":"x","title_casing":5,"whitespace_handling":"dash","remove_duplicate_artists":"no"}`), &p)
	if err != nil {
		t.Fatal(err)
	}
	if p.TrackNumberPadding != 2 || p.TitleCasing != "nothing" || p.WhitespaceHandling != "dash" || !p.RemoveDuplicateArtists {
		t.Errorf("%+v", p)
	}
	if json.Unmarshal([]byte(`{"track_number_padding":`), &p) == nil {
		t.Error("broken JSON must error")
	}
}

func TestNormalizeClampsPadding(t *testing.T) {
	for in, want := range map[int]int{-3: 2, 0: 2, 1: 1, 9: 9, 10: 9, 1 << 30: 9} {
		p := Defaults()
		p.TrackNumberPadding = in
		if got := Normalize(p).TrackNumberPadding; got != want {
			t.Errorf("padding %d -> %d, want %d", in, got, want)
		}
	}
}

// The album-artist TAG follows album_various_artists like the folder does (v2 transform_text).
func TestTransformVariousArtistsTag(t *testing.T) {
	tr := meta.Track{Title: "Song", Artists: []string{"The Weeknd"}, AlbumArtist: "Various Artists"}
	p := Defaults()
	if _, _, aa := Transform(tr, p); len(aa) != 1 || aa[0] != "Various Artists" {
		t.Errorf("on: got %q", aa)
	}
	p.AlbumVariousArtists = false
	if _, _, aa := Transform(tr, p); len(aa) != 1 || aa[0] != "The Weeknd" {
		t.Errorf("off: tag kept %q", aa)
	}
	tr.AlbumArtist = "Daft Punk"
	if _, _, aa := Transform(tr, p); aa[0] != "Daft Punk" {
		t.Errorf("off, real album artist changed: %q", aa)
	}
}
