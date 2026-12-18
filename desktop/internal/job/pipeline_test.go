package job

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/download"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/loudness"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	"github.com/anandprtp/Antra/desktop/internal/postcmd"
	"github.com/anandprtp/Antra/desktop/internal/sidecar"
	"github.com/anandprtp/Antra/desktop/internal/tag"
	"github.com/anandprtp/Antra/desktop/internal/verify"
)

// recPlacer is a Library that records what the job asked of it.
type recPlacer struct {
	dir   string
	rec   *[]string
	skip  bool
	calls []string // release-level calls, in order
	orph  []string
	keep  []string // what Orphans was told to keep
	m3u   []string // what WriteManifest wrote
}

func (p *recPlacer) Target(t meta.Track, out naming.Output) (string, string, bool, error) {
	*p.rec = append(*p.rec, "target")
	if p.skip {
		return "", filepath.Join(p.dir, "have.flac"), true, nil
	}
	return filepath.Join(p.dir, t.RowID+"t"+out.Ext), "", false, nil
}
func (p *recPlacer) Place(_ context.Context, t meta.Track, part string, out naming.Output) (string, error) {
	*p.rec = append(*p.rec, "place")
	final := filepath.Join(p.dir, t.RowID+"t"+out.Ext)
	return final, os.Rename(part, final)
}
func (p *recPlacer) Tidy(meta.Track) {}
func (p *recPlacer) EnsurePlaylistCopy(_ meta.Track, c string) string {
	p.calls = append(p.calls, "copy")
	return c
}
func (p *recPlacer) Renumber(string, []library.Row) map[string]string {
	p.calls = append(p.calls, "renumber")
	return nil
}
func (p *recPlacer) Orphans(_ string, keep []string) []string {
	p.calls = append(p.calls, "orphans")
	p.keep = keep
	return p.orph
}
func (p *recPlacer) Prune([]string) error { p.calls = append(p.calls, "prune"); return nil }
func (p *recPlacer) WriteManifest(_ string, paths []string) error {
	p.calls = append(p.calls, "manifest")
	p.m3u = paths
	return nil
}
func (p *recPlacer) AppendManifest(_ string, paths []string) error {
	p.calls = append(p.calls, "append")
	p.m3u = append(p.m3u, paths...)
	return nil
}
func (p *recPlacer) Leftovers(string) []string { return nil }

func pngBytes() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return b.Bytes()
}

// hooks replaces every step with a recorder; each test restores them.
func hooks(t *testing.T, rec *[]string) {
	t.Helper()
	oFetch, oConv, oArt, oLyr, oTags, oFile, oAn, oRG, oRun, oBatch, oVer, oPlan, oWX, oCaps :=
		fetchBody, convert, fetchArt, lyricsFor, writeTags, writeFile, analyse, writeRG, runTrackCmd, runBatchCmd, checkAudio, planExtra, writeExtra, ffCaps
	t.Cleanup(func() {
		fetchBody, convert, fetchArt, lyricsFor, writeTags, writeFile, analyse, writeRG, runTrackCmd, runBatchCmd, checkAudio, planExtra, writeExtra, ffCaps =
			oFetch, oConv, oArt, oLyr, oTags, oFile, oAn, oRG, oRun, oBatch, oVer, oPlan, oWX, oCaps
	})
	fetchBody = func(ctx context.Context, open download.Opener, part string, accept func(media.Kind) bool, p func(int64, int64)) (int64, error) {
		*rec = append(*rec, "download")
		return oFetch(ctx, open, part, accept, p)
	}
	convert = func(ctx context.Context, cfg Config, t meta.Track, source, part string) (string, string, naming.Output, error) {
		*rec = append(*rec, "convert")
		b, _ := os.ReadFile(part)
		os.WriteFile(part+".out", b, 0o644)
		return part + ".out", "Opus 160kbps", naming.Output{Ext: cfg.Format.Ext(), Kbps: 160, Source: source}, nil
	}
	fetchArt = func(context.Context, *http.Client, string) ([]byte, error) { return pngBytes(), nil }
	lyricsFor = func(context.Context, *lyrics.Fetcher, meta.Track) lyrics.Result {
		return lyrics.Result{Plain: "hi", Synced: "[00:01.00]hi", Provider: "x"}
	}
	writeTags = func(string, tag.Fields, tag.Options) error { *rec = append(*rec, "tag"); return nil }
	writeFile = func(p string, b []byte) error {
		switch filepath.Ext(p) {
		case ".jpg", ".png":
			*rec = append(*rec, "cover_file")
		case ".lrc", ".txt":
			*rec = append(*rec, "lyrics_file")
		}
		return os.WriteFile(p, b, 0o644)
	}
	analyse = func(context.Context, string, string) (loudness.Measure, error) {
		*rec = append(*rec, "rg")
		return loudness.Measure{Blocks: []float64{-20, -20, -20, -20, -20}, Peak: 0.5}, nil
	}
	writeRG = func(string, *tag.Gain, *tag.Gain) error { return nil }
	runTrackCmd = func(context.Context, postcmd.Config, map[string]string, string) string {
		*rec = append(*rec, "post")
		return ""
	}
	runBatchCmd = func(context.Context, postcmd.Config, map[string]string, string) string {
		*rec = append(*rec, "post_batch")
		return ""
	}
	checkAudio = func(context.Context, meta.Track, string, float64, *http.Client) (verify.Verdict, error) {
		*rec = append(*rec, "verify")
		return verify.Verdict{Ran: true, Match: true, Score: 0.1}, nil
	}
	planExtra = func([]sidecar.Entry, bool, bool, bool, string, time.Time) []sidecar.File { return nil }
	writeExtra = func([]sidecar.File) []error { return nil }
	ffCaps = func(context.Context, string) (ffmpeg.Caps, error) {
		return ffmpeg.Caps{Encoders: map[string]bool{"pcm_f32le": true}, Muxers: map[string]bool{"wav": true}}, nil
	}
}

func fullFiles() Files {
	return Files{Naming: naming.Defaults(), Lyrics: true, ReplayGain: true, Verify: true, VerifyThreshold: 0.35,
		CoverFile: true, CoverTemplate: "cover", LocalArtFormat: "jpg", EmbedSize: 1000, JPEGQuality: 90,
		Post: postcmd.Config{Enabled: true, Confirmed: true, Template: "x {path}"}}
}

var ogg = append([]byte("OggS"), make([]byte, 4000)...)

func TestPipelineOrder(t *testing.T) {
	c, fk, _ := setup(t)
	var rec []string
	hooks(t, &rec)
	fk.Stream("deezer", "111", ogg, "audio/ogg")
	p := &recPlacer{dir: t.TempDir(), rec: &rec}
	cfg := Config{Format: format.Opus, FFmpeg: "ff", Files: fullFiles()}
	tr := track
	tr.ArtURL = "https://art.example/x.png"
	res, err := DownloadTrack(ctx, c, p, tr, cfg, nil)
	if err != nil {
		t.Fatalf("%v %+v", err, res)
	}
	want := []string{"target", "download", "convert", "verify", "place", "tag", "cover_file", "lyrics_file", "rg", "post"}
	if !reflect.DeepEqual(rec, want) {
		t.Fatalf("order\n got %v\nwant %v", rec, want)
	}
	if res.loud == nil || res.gain == nil {
		t.Fatal("track measure not kept for album gain")
	}
}

func TestTagFailureIsANoteNotAFailure(t *testing.T) {
	c, fk, _ := setup(t)
	var rec []string
	hooks(t, &rec)
	writeTags = func(string, tag.Fields, tag.Options) error { return errors.New("disk full") }
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	p := &recPlacer{dir: t.TempDir(), rec: &rec}
	cfg := Config{Format: format.FLAC16, Files: Files{Naming: naming.Defaults()}}
	var evs []RowEvent
	tr := track
	tr.RowID = "r1"
	s := DownloadRelease(ctx, c, p, []meta.Track{tr}, cfg, func(e RowEvent) { evs = append(evs, e) })
	e, _ := final(evs, "r1")
	if s.Done != 1 || e.State != "done" {
		t.Fatalf("%+v %+v", s, e)
	}
	if !contains(e.Notes, "Saved, but its tags could not be written") {
		t.Fatalf("notes %v", e.Notes)
	}
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if strings.Contains(x, want) {
			return true
		}
	}
	return false
}

func TestVerifyMismatchMovesToNextSource(t *testing.T) {
	c, fk, _ := setup(t)
	var rec []string
	hooks(t, &rec)
	n := 0
	checkAudio = func(context.Context, meta.Track, string, float64, *http.Client) (verify.Verdict, error) {
		n++
		return verify.Verdict{Ran: true, Match: n > 1, Score: 0.5}, nil
	}
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": "222", "asin": nil}
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	fk.Stream("tidal", "222", flac(6000), "audio/flac")
	p := &recPlacer{dir: t.TempDir(), rec: &rec}
	cfg := Config{Format: format.FLAC16, Files: Files{Naming: naming.Defaults(), Verify: true, VerifyThreshold: 0.35}}
	res, err := DownloadTrack(ctx, c, p, track, cfg, nil)
	if err != nil || res.Source != "tidal" {
		t.Fatalf("%+v %v", res, err)
	}
	if !contains(res.Reasons, "deezer:lossless: wrong song") {
		t.Fatalf("reasons %v", res.Reasons)
	}
}

func albumRows(n, total int) []meta.Track {
	var ts []meta.Track
	for i := 1; i <= n; i++ {
		ts = append(ts, meta.Track{RowID: string(rune('a' + i)), Title: "T", Album: "Alb", AlbumArtist: "A", TrackNumber: i, TrackTotal: total, Kind: "album"})
	}
	return ts
}

func albumGains(t *testing.T, tracks []meta.Track) int {
	var rec []string
	hooks(t, &rec)
	albums := 0
	writeRG = func(_ string, _, album *tag.Gain) error {
		if album != nil {
			albums++
		}
		return nil
	}
	stub(t, func(_ context.Context, tr meta.Track, _ func(d, tot int64)) (Result, error) {
		m := loudness.Measure{Blocks: []float64{-20, -21, -19, -20, -20}, Peak: 0.6}
		return Result{Path: tr.RowID + ".flac", loud: &m, gain: &tag.Gain{DB: 2, Peak: 0.6}}, nil
	})
	DownloadRelease(ctx, nil, nil, tracks, Config{Files: Files{ReplayGain: true}}, func(RowEvent) {})
	return albums
}

func TestAlbumGainOnlyForWholeAlbum(t *testing.T) {
	if n := albumGains(t, albumRows(2, 3)); n != 0 {
		t.Fatalf("partial album got %d album gains", n)
	}
	if n := albumGains(t, albumRows(3, 3)); n != 3 {
		t.Fatalf("whole album got %d album gains, want 3", n)
	}
}

func playlistRun(t *testing.T, complete bool, prune string) (*recPlacer, Summary) {
	var rec []string
	hooks(t, &rec)
	stub(t, func(_ context.Context, tr meta.Track, _ func(d, tot int64)) (Result, error) {
		return Result{Path: filepath.Join("lib", "PL", tr.RowID+".flac")}, nil
	})
	p := &recPlacer{rec: &rec, orph: []string{filepath.Join("lib", "PL", "gone.flac")}}
	tracks := []meta.Track{{RowID: "a", Title: "A", PlaylistName: "PL", PlaylistPosition: 1, Kind: "playlist"},
		{RowID: "b", Title: "B", PlaylistName: "PL", PlaylistPosition: 2, Kind: "playlist"}}
	s := DownloadRelease(ctx, nil, p, tracks, Config{Complete: complete, Files: Files{Prune: prune}}, func(RowEvent) {})
	return p, s
}

func TestPartialPlaylistDoesNotPruneOrRenumber(t *testing.T) {
	p, _ := playlistRun(t, false, "auto")
	for _, c := range p.calls {
		if c == "orphans" || c == "prune" || c == "renumber" || c == "manifest" {
			t.Fatalf("partial run called %s (%v)", c, p.calls)
		}
	}
	if !contains(p.calls, "append") || len(p.m3u) != 2 { // GH #103: a sync run extends the .m3u
		t.Fatalf("partial run did not extend the m3u: %v %v", p.calls, p.m3u)
	}
	p, s := playlistRun(t, true, "ask")
	want := []string{"copy", "copy", "orphans", "renumber", "manifest"} // ask never asks the library to prune
	if !reflect.DeepEqual(p.calls, want) {
		t.Fatalf("complete ask run %v, want %v", p.calls, want)
	}
	if !reflect.DeepEqual(s.Orphans, []string{"gone.flac"}) || s.Pruned != nil {
		t.Fatalf("orphans %v pruned %v", s.Orphans, s.Pruned)
	}
	if len(s.OrphanPaths) != 1 || filepath.Base(s.OrphanPaths[0]) != "gone.flac" {
		t.Fatalf("orphan paths %v", s.OrphanPaths)
	}
	p, s = playlistRun(t, true, "auto")
	want = []string{"copy", "copy", "orphans", "prune", "renumber", "manifest"}
	if !reflect.DeepEqual(p.calls, want) {
		t.Fatalf("complete auto run %v, want %v", p.calls, want)
	}
	if !reflect.DeepEqual(s.Pruned, []string{"gone.flac"}) || s.Orphans != nil {
		t.Fatalf("auto: pruned %v orphans %v", s.Pruned, s.Orphans)
	}
	p, _ = playlistRun(t, true, "off")
	if contains(p.calls, "orphans") || contains(p.calls, "prune") {
		t.Fatalf("off run %v", p.calls)
	}
}

func TestArtRefusesNonHTTPSRedirect(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(pngBytes()) }))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/c.png", http.StatusFound)
	}))
	defer tls.Close()
	hc := tls.Client()
	if _, err := getArt(ctx, hc, tls.URL+"/c.png"); err == nil {
		t.Fatal("followed a redirect to http")
	}
	if hc.CheckRedirect != nil {
		t.Fatal("the shared client was changed")
	}
}

func TestFinishAfterCancelIsQuiet(t *testing.T) {
	var rec []string
	hooks(t, &rec)
	fetchArt = func(context.Context, *http.Client, string) ([]byte, error) { return nil, errors.New("cancelled") }
	c, cancel := context.WithCancel(ctx)
	cancel()
	tr := track
	tr.ArtURL = "https://x/y.png"
	notes, _, _ := finish(c, Config{FFmpeg: "ff", Files: fullFiles()}, tr, filepath.Join(t.TempDir(), "a.flac"), "deezer", "", false)
	// the file is already placed: tags are still written with what is in hand,
	// only the network steps (cover, lyrics) and later steps are skipped
	if len(notes) != 0 || !reflect.DeepEqual(rec, []string{"tag"}) {
		t.Fatalf("notes %v steps %v, want only tag", notes, rec)
	}
}

func TestAutoPruneSkippedWhenARowFailed(t *testing.T) {
	// A row that failed this run has no path in keep, so its old copy looks
	// like an orphan: auto must report, not delete, on such a run.
	var rec []string
	hooks(t, &rec)
	stub(t, func(_ context.Context, tr meta.Track, _ func(d, tot int64)) (Result, error) {
		if tr.RowID == "b" {
			return Result{}, errors.New("no source")
		}
		return Result{Path: filepath.Join("lib", "PL", tr.RowID+".flac")}, nil
	})
	p := &recPlacer{rec: &rec, orph: []string{filepath.Join("lib", "PL", "02 - B.flac")}}
	tracks := []meta.Track{{RowID: "a", Title: "A", PlaylistName: "PL", PlaylistPosition: 1, Kind: "playlist"},
		{RowID: "b", Title: "B", PlaylistName: "PL", PlaylistPosition: 2, Kind: "playlist"}}
	s := DownloadRelease(ctx, nil, p, tracks, Config{Complete: true, Files: Files{Prune: "auto"}}, func(RowEvent) {})
	if s.Failed != 1 || contains(p.calls, "prune") || s.Pruned != nil {
		t.Fatalf("failed=%d calls %v pruned %v", s.Failed, p.calls, s.Pruned)
	}
	if !reflect.DeepEqual(s.Orphans, []string{"02 - B.flac"}) {
		t.Fatalf("orphans %v", s.Orphans)
	}
}

func TestCoverFileUsesNormalizedReplacement(t *testing.T) {
	// A stored replacement holding a separator is normalized to "_" everywhere
	// else; the cover file name must use that same value.
	var rec []string
	hooks(t, &rec)
	writeFile = func(p string, b []byte) error { rec = append(rec, filepath.Base(p)); return nil }
	n := naming.Defaults()
	n.IllegalCharacterReplacement = "/"
	coverFiles(t.TempDir(), pngBytes(), Files{CoverTemplate: "a?b", Naming: n})
	if !reflect.DeepEqual(rec, []string{"a_b.jpg"}) {
		t.Fatalf("wrote %v, want a_b.jpg", rec)
	}
}

// TestPriorRowsJoinPlaylistEnd: a resumed playlist run gets the rows saved earlier; the .m3u lists every file in
// playlist order and none of them is an orphan (I2). A prior failure keeps auto prune from deleting.
func TestPriorRowsJoinPlaylistEnd(t *testing.T) {
	var rec []string
	hooks(t, &rec)
	d := t.TempDir()
	f := func(id string) string { p := filepath.Join(d, id+".flac"); os.WriteFile(p, nil, 0o644); return p } // prior files must exist
	stub(t, func(_ context.Context, tr meta.Track, _ func(d, tot int64)) (Result, error) {
		return Result{Path: f(tr.RowID)}, nil
	})
	pl := func(id string, pos int) meta.Track {
		return meta.Track{RowID: id, Title: id, PlaylistName: "PL", PlaylistPosition: pos, Kind: "playlist"}
	}
	p := &recPlacer{rec: &rec}
	prior := []Prior{{Track: pl("a", 1), Path: f("a")}, {Track: pl("b", 2), Path: f("b")}}
	DownloadRelease(ctx, nil, p, []meta.Track{pl("c", 3)}, Config{Complete: true, Prior: prior, Files: Files{Prune: "ask"}}, func(RowEvent) {})
	if !reflect.DeepEqual(p.m3u, []string{f("a"), f("b"), f("c")}) || !reflect.DeepEqual(p.keep, p.m3u) {
		t.Fatalf("m3u %v keep %v", p.m3u, p.keep)
	}
	p = &recPlacer{rec: &rec, orph: []string{"old.flac"}}
	s := DownloadRelease(ctx, nil, p, []meta.Track{pl("c", 3)}, Config{Complete: true, Prior: prior, PriorFailed: 1, Files: Files{Prune: "auto"}}, func(RowEvent) {})
	if contains(p.calls, "prune") || len(s.Orphans) != 1 {
		t.Fatalf("calls %v orphans %v", p.calls, s.Orphans)
	}
}
