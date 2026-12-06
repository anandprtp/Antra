package job

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/tag"
)

// TestSmokeEndToEnd is the offline stand-in for the dev-stack run (the dev gateway has no free
// lane): fake free lane, real FFmpeg, real library, real tags, cover over TLS, gateway lyrics.
func TestSmokeEndToEnd(t *testing.T) {
	ff := needFF(t)
	c, fk, _ := setup(t)
	writeTags = tag.Write // setup stubs it for the byte-compare tests
	body := gen(t, ff, "sine=f=440:d=3", "-ac", "2", "-c:a", "flac", "-f", "flac")
	fk.Stream("deezer", "111", body, "audio/flac")
	fk.LyricsBody = map[string]any{"plain": "one\ntwo\nthree\nfour",
		"lines": []map[string]any{{"t": 200, "text": "one"}, {"t": 700, "text": "two"}, {"t": 1200, "text": "three"}, {"t": 1700, "text": "four"}}}
	art := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(pngBytes()) }))
	defer art.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	defer dead.Close()
	root := t.TempDir()
	open := func(p naming.Prefs) *library.Library {
		l, err := library.Open(library.Options{Root: root, Naming: p, Renumber: true})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	tr := meta.Track{RowID: "r", Title: "Smoke", Artist: "The Band", Artists: []string{"The Band"}, Album: "Test Album",
		AlbumArtist: "The Band", ISRC: "USUM72401994", DeezerID: "111", DurationMs: 3000, TrackNumber: 1, TrackTotal: 1,
		DiscNumber: 1, Year: 2021, ReleaseDate: "2021-05-01", Kind: "album", ArtURL: art.URL + "/c.png"}
	files := Files{Naming: naming.Defaults(), Lyrics: true, ReplayGain: true, Provenance: true, Version: "test",
		EmbedSize: 1000, JPEGQuality: 90, CoverFile: true, CoverTemplate: "cover", LocalArtFormat: "jpg"}
	cfg := Config{Format: format.FLAC16, FFmpeg: ff, HTTP: art.Client(), Root: root, Files: files,
		Lyrics: &lyrics.Fetcher{Gateway: c.Lyrics, HTTP: dead.Client(), LRCLIB: dead.URL, LRCRed: dead.URL, Boidu: dead.URL, LyricsPlus: []string{dead.URL}}}
	var evs []RowEvent
	s := DownloadRelease(ctx, c, open(naming.Defaults()), []meta.Track{tr}, cfg, func(e RowEvent) { evs = append(evs, e) })
	e, _ := final(evs, "r")
	if s.Done != 1 || e.Result == nil {
		t.Fatalf("%+v %+v", s, e)
	}
	got := e.Result.Path
	if want := filepath.Join(root, "The Band", "2021 - Test Album", "01 - Smoke.flac"); !strings.EqualFold(got, want) {
		t.Fatalf("path %q, want %q", got, want)
	}
	if len(e.Notes) != 0 {
		t.Fatalf("notes %v", e.Notes)
	}
	info := ffText(ff, got)
	for _, w := range []string{"Smoke", "The Band", "Test Album", "attached pic", "REPLAYGAIN_TRACK_GAIN", "REPLAYGAIN_ALBUM_GAIN", "ANTRA_VERSION"} {
		if !strings.Contains(strings.ToUpper(info), strings.ToUpper(w)) {
			t.Fatalf("ffmpeg -i lacks %q:\n%s", w, info)
		}
	}
	if f, err := tag.Read(got); err != nil || !strings.Contains(f.SyncedLyrics, "[00:00.70]two") {
		t.Fatalf("synced lyrics not embedded: %+v %v", f.SyncedLyrics, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(got), "cover.jpg")); err != nil {
		t.Fatal("cover file missing")
	}

	// a second run skips, and a new template finds the same song (no duplicate)
	evs = nil
	if s := DownloadRelease(ctx, c, open(naming.Defaults()), []meta.Track{tr}, cfg, func(e RowEvent) { evs = append(evs, e) }); s.Skipped != 1 {
		t.Fatalf("second run %+v", s)
	}
	p := naming.Defaults()
	p.AlbumTrackFilenameTemplate = "{artist} - {title}"
	if s := DownloadRelease(ctx, c, open(p), []meta.Track{tr}, cfg, func(RowEvent) {}); s.Skipped != 1 {
		t.Fatalf("new template run %+v", s)
	}
	n := 0
	filepath.Walk(root, func(path string, _ os.FileInfo, _ error) error {
		if strings.HasSuffix(path, ".flac") {
			n++
		}
		return nil
	})
	if n != 1 {
		t.Fatalf("%d flac files, want 1", n)
	}

	// Opus: no embedded lyrics, so the .lrc goes beside the file
	cfg.Format = format.Opus
	opRoot := t.TempDir()
	l, _ := library.Open(library.Options{Root: opRoot, Naming: naming.Defaults()})
	evs = nil
	DownloadRelease(ctx, c, l, []meta.Track{tr}, cfg, func(e RowEvent) { evs = append(evs, e) })
	e, _ = final(evs, "r")
	if e.Result == nil || !strings.HasSuffix(e.Result.Path, ".opus") {
		t.Fatalf("opus run %+v", e)
	}
	if b, err := os.ReadFile(strings.TrimSuffix(e.Result.Path, ".opus") + ".lrc"); err != nil || !strings.Contains(string(b), "two") {
		t.Fatalf("lrc: %q %v", b, err)
	}
}
