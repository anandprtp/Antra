package job

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

func streamOpens(fk *freelanetest.Server) (n int) {
	for p, c := range fk.Hits {
		if strings.HasPrefix(p, "/go/v1/free/stream/") {
			n += c
		}
	}
	return n
}

// I1: a non-FLAC target with no FFmpeg opens nothing and searches nothing.
func TestNoFFmpegMP3OpensNothing(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"tidal": "222", "asin": "B000000001"}
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	yt := hit("youtube", track.Title, track.Artist)
	_, err := DownloadTrack(ctx, c, p, track, Config{Format: format.MP3, Direct: map[string]direct.Source{"youtube": yt}}, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || streamOpens(fk) != 0 || fk.Hits["/go/v1/free/ids"] != 0 || yt.opened != 0 {
		t.Fatalf("%v opens=%d ids=%d yt=%d", err, streamOpens(fk), fk.Hits["/go/v1/free/ids"], yt.opened)
	}
	for _, r := range ns.Reasons {
		if !strings.HasSuffix(r, needsFF) {
			t.Fatalf("reason %q", r)
		}
	}
}

// I1: a FLAC target with no FFmpeg skips the MP4-only steps and only opens deezer.
func TestNoFFmpegFLACOpensOnlyDeezer(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"tidal": "222", "asin": "B000000001"}
	fk.Stream("tidal", "222", []byte("\x00\x00\x00 ftypmp4 not flac data"), "audio/mp4")
	fk.Stream("amazon", "B000000001", []byte("\x00\x00\x00 ftypmp4 not flac data"), "audio/mp4")
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, p, track, Config{Format: format.FLAC}, nil)
	if err != nil || r.Source != "deezer" || streamOpens(fk) != 1 || fk.Hits["/go/v1/free/stream/deezer/111"] != 1 ||
		r.Reasons[0] != "tidal:hires: "+needsFF || r.Reasons[1] != "amazon:hires: "+needsFF {
		t.Fatalf("%+v %v opens=%d", r, err, streamOpens(fk))
	}
}

// I2: flac24 without the fallback refuses a 16-bit body; with it the body is kept and labelled.
func TestFLAC24No16Refuses16Bit(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"tidal": "222"}
	fk.Stream("tidal", "222", flac(5000), "audio/flac")
	cfg := Config{Format: format.FLAC24, FFmpeg: "unused-ffmpeg"} // raw FLAC: FFmpeg never runs
	r, err := DownloadTrack(ctx, c, p, track, cfg, nil)
	if err == nil || p.placed != 0 || r.Reasons[0] != "tidal:hires: only 16-bit, refused" {
		t.Fatalf("%+v %v", r, err)
	}
	cfg.Allow16 = true
	r, err = DownloadTrack(ctx, c, p, track, cfg, nil)
	if err != nil || r.Source != "tidal" || r.Format != "FLAC 16-bit/44.1kHz" {
		t.Fatalf("allow16: %+v %v", r, err)
	}
}

func TestFLAC24No16RefusesProbed16Bit(t *testing.T) {
	oldP := probeFF
	probeFF = func(context.Context, string, string) (ffmpeg.Info, error) {
		return ffmpeg.Info{Codec: "flac", Bits: 16, SampleRate: 44100}, nil
	}
	defer func() { probeFF = oldP }()
	part := filepath.Join(t.TempDir(), "t.flac.part")
	os.WriteFile(part, []byte("\x00\x00\x00 ftypmp4 not flac data"), 0o644)
	_, _, _, err := prepare(ctx, Config{Format: format.FLAC24, FFmpeg: "x"}, track, "tidal", part)
	var rf *refusal
	if !errors.As(err, &rf) || rf.why != "only 16-bit, refused" {
		t.Fatalf("%v", err)
	}
}

// F1: flac16 with an unknown bit depth is converted to s16, never copied.
func TestFLAC16UnknownBitsConverted(t *testing.T) {
	oldP, oldR := probeFF, runFF
	probeFF = func(context.Context, string, string) (ffmpeg.Info, error) {
		return ffmpeg.Info{Codec: "flac", Bits: 0, SampleRate: 44100}, nil
	}
	var got ffmpeg.Job
	runFF = func(_ context.Context, _ string, j ffmpeg.Job) error {
		got = j
		return os.WriteFile(j.Out, []byte("x"), 0o644)
	}
	defer func() { probeFF, runFF = oldP, oldR }()
	part := filepath.Join(t.TempDir(), "t.flac.part")
	os.WriteFile(part, []byte("\x00\x00\x00 ftypmp4 not flac data"), 0o644)
	_, label, _, err := prepare(ctx, Config{Format: format.FLAC16, FFmpeg: "x"}, track, "tidal", part)
	if err != nil || got.Codec != "flac" || got.SampleFmt != "s16" || got.Rate != 0 || label != "FLAC 16-bit/44.1kHz" {
		t.Fatalf("%+v %q %v", got, label, err)
	}
}

// BUG-4: a 30 s preview of a 200 s track is refused (next source), a full-length file is not.
func TestPreviewLengthRefused(t *testing.T) {
	oldP, oldR := probeFF, runFF
	secs := 30.0
	probeFF = func(context.Context, string, string) (ffmpeg.Info, error) {
		return ffmpeg.Info{Codec: "aac", Kbps: 266, SampleRate: 44100, Seconds: secs}, nil
	}
	runFF = func(_ context.Context, _ string, j ffmpeg.Job) error { return os.WriteFile(j.Out, []byte("x"), 0o644) }
	defer func() { probeFF, runFF = oldP, oldR }()
	part := filepath.Join(t.TempDir(), "t.m4a.part")
	os.WriteFile(part, []byte("\x00\x00\x00 ftypM4A aac data here"), 0o644)
	_, _, _, err := prepare(ctx, Config{Format: format.AAC, FFmpeg: "x"}, track, "apple", part)
	var rf *refusal
	if !errors.As(err, &rf) || !strings.Contains(rf.why, "preview or cut-off") {
		t.Fatalf("30 s of 200 s not refused: %v", err)
	}
	secs = 199.5
	_, label, _, err := prepare(ctx, Config{Format: format.AAC, FFmpeg: "x"}, track, "apple", part)
	if err != nil || label != "AAC 256kbps" { // copied Apple AAC measures 266, labelled 256
		t.Fatalf("full length: %q %v", label, err)
	}
	short := track
	short.DurationMs = 15000 // short tracks are never judged
	secs = 5
	if _, _, _, err := prepare(ctx, Config{Format: format.AAC, FFmpeg: "x"}, short, "apple", part); err != nil {
		t.Fatalf("short track refused: %v", err)
	}
}

func TestNominalKbps(t *testing.T) {
	for in, want := range map[int]int{266: 256, 256: 256, 320: 320, 310: 320, 130: 128, 200: 192, 240: 240, 0: 0} {
		if got := nominalKbps(in); got != want {
			t.Errorf("nominalKbps(%d) = %d, want %d", in, got, want)
		}
	}
}

// M1: a kept part survives steps that fail before they claim it.
func TestUnclaimedFailureKeepsPart(t *testing.T) {
	c, fk, p := setup(t)
	tr := track
	tr.DeezerID = ""
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": nil, "asin": nil}
	part := filepath.Join(p.dir, "t.flac.part")
	os.WriteFile(part, flac(100), 0o644)
	os.WriteFile(part+".src", []byte("netease::9"), 0o600)
	if _, err := DownloadTrack(ctx, c, p, tr, cfg16, nil); !errors.Is(err, ErrNoSource) {
		t.Fatalf("%v", err)
	}
	if _, e := os.Stat(part); e != nil {
		t.Fatal("unrelated failing step removed the kept part")
	}
}

// M2: a claiming step that fails also removes the conversion leftovers.
func TestFailRemovesOutFiles(t *testing.T) {
	c, fk, p := setup(t)
	fk.Stream("deezer", "111", []byte("fLaC"), "audio/flac")
	part := filepath.Join(p.dir, "t.flac.part")
	os.WriteFile(part+".out", []byte("x"), 0o644)
	os.WriteFile(part+".out.tmp", []byte("x"), 0o644)
	DownloadTrack(ctx, c, p, track, cfg16, nil)
	for _, f := range []string{part, part + ".src", part + ".out", part + ".out.tmp"} {
		if _, e := os.Stat(f); !os.IsNotExist(e) {
			t.Fatalf("%s left", f)
		}
	}
}

// M3: an existing target clears the leftovers, on the skip path and when Place loses a race.
func TestExistsClearsLeftovers(t *testing.T) {
	c, _, p := setup(t)
	part := filepath.Join(p.dir, "t.flac.part")
	for _, f := range []string{part, part + ".src", part + ".out", part + ".out.tmp"} {
		os.WriteFile(f, []byte("x"), 0o644)
	}
	p.exists = true
	if r, err := DownloadTrack(ctx, c, p, track, cfg16, nil); err != nil || !r.Skipped {
		t.Fatalf("%+v %v", r, err)
	}
	for _, f := range []string{part, part + ".src", part + ".out", part + ".out.tmp"} {
		if _, e := os.Stat(f); !os.IsNotExist(e) {
			t.Fatalf("%s left", f)
		}
	}
}

type racePlacer struct{ placer }

func (p *racePlacer) Place(context.Context, meta.Track, string, naming.Output) (string, error) {
	p.exists = true
	return "", errors.New("library: already exists")
}

func TestPlaceRaceClearsPart(t *testing.T) {
	c, fk, p := setup(t)
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	rp := &racePlacer{placer: *p}
	if _, err := DownloadTrack(ctx, c, rp, track, cfg16, nil); err == nil {
		t.Fatal("want the place error")
	}
	part := filepath.Join(p.dir, "t.flac.part")
	for _, f := range []string{part, part + ".src"} {
		if _, e := os.Stat(f); !os.IsNotExist(e) {
			t.Fatalf("%s left", f)
		}
	}
}

// M4: a success after the gateway's daily limit says so.
func TestDailyLimitFlagOnDirectSuccess(t *testing.T) {
	c, fk, p := setup(t)
	fk.PerDay = 0
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	ne := hit("netease", track.Title, track.Artist)
	ne.body = flacWith(direct.MinFLACBytes+10, 16, 44100)
	r, err := DownloadTrack(ctx, c, p, track, Config{Format: format.FLAC16, Direct: map[string]direct.Source{"netease": ne}}, nil)
	if err != nil || r.Source != "netease" || !r.DailyLimit {
		t.Fatalf("%+v %v", r, err)
	}
}

// M6: a different file of the same direct result never resumes onto the old part.
type idSource struct {
	*fakeSource
	ident string
	froms []int64
}

func (s *idSource) Identity(context.Context, direct.Result) (string, error) { return s.ident, nil }
func (s *idSource) Open(ctx context.Context, r direct.Result, from int64) (*freelane.Stream, error) {
	s.froms = append(s.froms, from)
	return s.fakeSource.Open(ctx, r, from)
}

func TestDirectResumeKeyNamesTheFile(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": nil, "asin": nil}
	tr := track
	tr.DeezerID = "" // no gateway step claims the part before netease
	body := flacWith(direct.MinFLACBytes+10, 16, 44100)
	src := &idSource{fakeSource: hit("netease", track.Title, track.Artist), ident: "itag251:999"}
	src.body = body
	part := filepath.Join(p.dir, "t.flac.part")
	os.WriteFile(part, body[:100], 0o644)
	os.WriteFile(part+".src", []byte("netease::9"), 0o600) // written by an older run for another file
	r, err := DownloadTrack(ctx, c, p, tr, Config{Format: format.FLAC16, Direct: map[string]direct.Source{"netease": src}}, nil)
	if err != nil || r.Source != "netease" || len(src.froms) != 1 || src.froms[0] != 0 {
		t.Fatalf("%+v %v froms=%v", r, err, src.froms)
	}
}
