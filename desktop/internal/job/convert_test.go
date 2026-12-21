package job

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/match"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// fakeSource is a direct.Source serving one body for every result it returns.
type fakeSource struct {
	name    string
	results []direct.Result
	body    []byte
	err     error
	opened  int
}

func (f *fakeSource) Name() string { return f.name }
func (f *fakeSource) Search(context.Context, meta.Track, format.Format) ([]direct.Result, error) {
	return f.results, f.err
}
func (f *fakeSource) Open(_ context.Context, _ direct.Result, from int64) (*freelane.Stream, error) {
	f.opened++
	return &freelane.Stream{Body: io.NopCloser(bytes.NewReader(f.body[from:])), Status: 200, Start: from, Total: int64(len(f.body))}, nil
}

func hit(name, title, artist string) *fakeSource {
	return &fakeSource{name: name, results: []direct.Result{{Source: name, ID: "9",
		Candidate: match.Candidate{Title: title, Artists: []string{artist}, DurationMs: 200000}}}}
}

func needFF(t *testing.T) string {
	t.Helper()
	ff, err := ffmpeg.Find()
	if err != nil {
		t.Skip("ffmpeg not found; skipping a case that needs it")
	}
	return ff
}

// gen makes a body with ffmpeg from a lavfi source (output options then the -f muxer).
func gen(t *testing.T, ff, src string, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "gen")
	a := append([]string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", src}, args...)
	if b, err := exec.Command(ff, append(a, out)...).CombinedOutput(); err != nil {
		t.Fatalf("gen: %v %s", err, b)
	}
	b, _ := os.ReadFile(out)
	return b
}

const sine = "sine=f=440:d=2"

func libSetup(t *testing.T) (*freelane.Client, *freelanetest.Server, *library.Library, string) {
	c, fk, _ := setup(t)
	root := t.TempDir()
	l, err := library.Open(library.Options{Root: root, Naming: naming.Defaults(), Renumber: true})
	if err != nil {
		t.Fatal(err)
	}
	return c, fk, l, root
}

func probe(t *testing.T, ff, p string) ffmpeg.Info {
	t.Helper()
	i, err := ffmpeg.Probe(ctx, ff, p)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func ffText(ff, p string) string {
	b, _ := exec.Command(ff, "-hide_banner", "-i", p).CombinedOutput()
	return string(b)
}

var tagged = meta.Track{Title: "Tagged Song", Artist: "The Lanterns", Album: "Night", ISRC: "USUM72401994", DeezerID: "111"} // no length: the fixtures are seconds long and the preview guard would refuse them

func TestFLAC24TidalMP4Remuxed(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"tidal": "222"}
	fk.Stream("tidal", "222", gen(t, ff, sine, "-ac", "2", "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "mp4"), "audio/mp4")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC24, FFmpeg: ff}, nil)
	if err != nil || r.Format != "FLAC 24-bit/96kHz" || r.Source != "tidal" || !strings.HasSuffix(r.Path, ".flac") {
		t.Fatalf("%+v %v", r, err)
	}
	if i := probe(t, ff, r.Path); i.Codec != "flac" || i.Bits != 24 || i.SampleRate != 96000 {
		t.Fatalf("%+v", i)
	}
}

func TestFLAC16Downconverts(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.Stream("deezer", "111", gen(t, ff, sine, "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "flac"), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC16, FFmpeg: ff}, nil)
	if err != nil || r.Format != "FLAC 16-bit/48kHz" {
		t.Fatalf("%+v %v", r, err)
	}
	if i := probe(t, ff, r.Path); i.Bits != 16 || i.SampleRate != 48000 {
		t.Fatalf("%+v", i)
	}
}

func TestFLAC16RawWithoutFFmpeg(t *testing.T) {
	c, fk, lib, _ := libSetup(t)
	body, _ := os.ReadFile("../library/testdata/tiny.flac")
	fk.Stream("deezer", "111", body, "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC16}, nil)
	if err != nil || r.Source != "deezer" || r.Format != "FLAC 16-bit/44.1kHz" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestRaw24OnFLAC16NeedsFFmpeg(t *testing.T) {
	c, fk, lib, _ := libSetup(t)
	fk.Stream("deezer", "111", flacWith(5000, 24, 96000), "audio/flac")
	_, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC16}, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || ns.Reasons[0] != "deezer:lossless: needs FFmpeg (not found)" {
		t.Fatalf("%v", err)
	}
}

func TestLosslessJobRefusesAAC(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"tidal": "222", "asin": "B000000001"}
	fk.Stream("tidal", "222", gen(t, ff, sine, "-c:a", "aac", "-b:a", "128k", "-f", "ipod"), "audio/mp4")
	fk.Stream("amazon", "B000000001", gen(t, ff, sine, "-c:a", "flac", "-f", "flac"), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC16, FFmpeg: ff}, nil)
	if err != nil || r.Source != "amazon" || r.Reasons[1] != "tidal:lossless: lossy, refused" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestALACAppleCopiedWithTags(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"apple": "333"}
	fk.Stream("apple", "333", gen(t, ff, sine, "-ar", "96000", "-c:a", "alac", "-sample_fmt", "s32p", "-f", "ipod"), "audio/mp4")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.ALAC, FFmpeg: ff}, nil)
	if err != nil || r.Source != "apple" || r.Format != "ALAC 24-bit/96kHz" || !strings.HasSuffix(r.Path, ".m4a") {
		t.Fatalf("%+v %v", r, err)
	}
	if fk.LastIDs["with"] != "apple" || probe(t, ff, r.Path).Codec != "alac" || !strings.Contains(ffText(ff, r.Path), "Tagged Song") {
		t.Fatal("not alac with tags, or ids asked without apple")
	}
}

func TestALACFromFLACWhenNoAppleID(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.Stream("deezer", "111", gen(t, ff, sine, "-c:a", "flac", "-f", "flac"), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.ALAC, FFmpeg: ff}, nil)
	if err != nil || r.Source != "deezer" || r.Reasons[0] != "apple:lossless: not available" || probe(t, ff, r.Path).Codec != "alac" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestMP3DeezerCopied(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.Stream("deezer", "111", gen(t, ff, sine, "-c:a", "libmp3lame", "-b:a", "320k", "-f", "mp3"), "audio/mpeg")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.MP3, FFmpeg: ff}, nil)
	if err != nil || r.Source != "deezer" || r.Format != "MP3 320kbps" || !strings.Contains(ffText(ff, r.Path), "Tagged Song") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestMP3FromYouTubeCapped(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	for _, s := range []string{"deezer", "tidal", "amazon"} {
		fk.NotFound[s] = true
	}
	fk.IDsBody = map[string]any{"tidal": "222", "asin": "B000000001"}
	yt := hit("youtube", tagged.Title, tagged.Artist)
	yt.body = gen(t, ff, "anoisesrc=d=4:a=0.5:c=white", "-ac", "2", "-ar", "44100", "-c:a", "aac", "-b:a", "130k", "-f", "ipod")
	cfg := Config{Format: format.MP3, FFmpeg: ff, Direct: map[string]direct.Source{"netease": &fakeSource{name: "netease"}, "youtube": yt}}
	r, err := DownloadTrack(ctx, c, lib, tagged, cfg, nil)
	if err != nil || r.Source != "youtube" || r.Format != "MP3 128kbps" {
		t.Fatalf("%+v %v", r, err)
	}
	if i := probe(t, ff, r.Path); i.Codec != "mp3" || i.Kbps > 130 {
		t.Fatalf("%+v", i)
	}
}

func TestOpusAmazonCopied(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"asin": "B000000001"}
	fk.Stream("amazon", "B000000001", gen(t, ff, sine, "-c:a", "libopus", "-b:a", "128k", "-f", "mp4"), "audio/mp4")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.Opus, FFmpeg: ff}, nil)
	if err != nil || r.Source != "amazon" || !strings.HasSuffix(r.Path, ".opus") || probe(t, ff, r.Path).Codec != "opus" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestDailyLimitMP3UsesJioSaavn(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.PerDay = 0
	fk.Stream("deezer", "111", gen(t, ff, sine, "-c:a", "libmp3lame", "-f", "mp3"), "audio/mpeg")
	js := hit("jiosaavn", tagged.Title, tagged.Artist)
	js.body = gen(t, ff, sine, "-c:a", "libmp3lame", "-b:a", "320k", "-f", "mp3")
	cfg := Config{Format: format.MP3, FFmpeg: ff, Direct: map[string]direct.Source{"jiosaavn": js}}
	r, err := DownloadTrack(ctx, c, lib, tagged, cfg, nil)
	if err != nil || r.Source != "jiosaavn" || r.Reasons[0] != "deezer:mp3: daily limit reached" || r.Reasons[1] != "qobuz:mp3: skipped (daily limit)" ||
		r.Reasons[3] != "deezer:lossless: skipped (daily limit)" || fk.Hits["/go/v1/free/ids"] != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestDailyLimitFLAC24NoNetease(t *testing.T) {
	c, fk, lib, _ := libSetup(t)
	fk.PerDay = 0
	fk.IDsBody = map[string]any{"tidal": "222"}
	fk.Stream("tidal", "222", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC24, Allow16: true}, nil)
	var dl *ErrDailyLimit
	if !errors.As(err, &dl) || r.Reasons[len(r.Reasons)-1] != "netease: not configured" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNoISRCNoIDsDirectTried(t *testing.T) {
	c, fk, lib, _ := libSetup(t)
	tr := tagged
	tr.ISRC, tr.DeezerID = "", ""
	ne := hit("netease", tr.Title, tr.Artist)
	ne.body = flacWith(direct.MinFLACBytes+10, 16, 44100)
	r, err := DownloadTrack(ctx, c, &placer{dir: t.TempDir()}, tr, Config{Format: format.FLAC16, Direct: map[string]direct.Source{"netease": ne}}, nil)
	if err != nil || r.Source != "netease" || fk.Hits["/go/v1/free/ids"] != 0 || r.Reasons[0] != "deezer:lossless: no ISRC" {
		t.Fatalf("%+v %v", r, err)
	}
	_ = lib
}

// An Amazon link's track has its ASIN but no ISRC: the Amazon step streams that ASIN (v2 amazon_asin) instead of failing
// "no ISRC" everywhere, and no id lookup is spent.
func TestAmazonLinkASINWithoutISRC(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	tr := tagged
	tr.ISRC, tr.DeezerID, tr.AmazonASIN = "", "", "B00122ERNQ"
	fk.Stream("amazon", "B00122ERNQ", gen(t, ff, sine, "-c:a", "flac", "-f", "flac"), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tr, Config{Format: format.FLAC16, FFmpeg: ff}, nil)
	if err != nil || r.Source != "amazon" || fk.Hits["/go/v1/free/ids"] != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestStrictRejectsMidScore(t *testing.T) {
	tr := meta.Track{Title: "Midnight Train Home", Artist: "The Lanterns", DurationMs: 200000}
	c, _, _ := setup(t)
	mk := func() *fakeSource {
		s := hit("netease", "Midnight Train Home", "Lantern Band")
		s.body = flacWith(direct.MinFLACBytes+10, 16, 44100)
		return s
	}
	if sc := match.Score(tr, mk().results[0].Candidate); sc < 0.70 || sc >= 0.85 {
		t.Fatalf("fixture score %v", sc)
	}
	r, err := DownloadTrack(ctx, c, &placer{dir: t.TempDir()}, tr, Config{Format: format.FLAC16, Strict: true, Direct: map[string]direct.Source{"netease": mk()}}, nil)
	if err == nil || r.Reasons[len(r.Reasons)-1] != "netease: no match" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := DownloadTrack(ctx, c, &placer{dir: t.TempDir()}, tr, Config{Format: format.FLAC16, Direct: map[string]direct.Source{"netease": mk()}}, nil); err != nil || r.Source != "netease" {
		t.Fatalf("non-strict: %+v %v", r, err)
	}
}

func TestFFmpegFailureLeavesNothing(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, root := libSetup(t)
	fk.Stream("deezer", "111", gen(t, ff, sine, "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "flac"), "audio/flac")
	old := runFF
	runFF = func(ctx context.Context, ff string, j ffmpeg.Job) error { j.Codec = "nope"; return old(ctx, ff, j) }
	defer func() { runFF = old }()
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC16, FFmpeg: ff}, nil)
	if err == nil || r.Reasons[0] != "deezer:lossless: conversion failed" {
		t.Fatalf("%+v %v", r, err)
	}
	if files := walk(root); len(files) != 0 {
		t.Fatalf("left: %v", files)
	}
}

func TestCancelDuringConversion(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, root := libSetup(t)
	fk.Stream("deezer", "111", gen(t, ff, sine, "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "flac"), "audio/flac")
	cctx, cancel := context.WithCancel(ctx)
	old := runFF
	runFF = func(ctx context.Context, ff string, j ffmpeg.Job) error { cancel(); return old(ctx, ff, j) }
	defer func() { runFF = old }()
	_, err := DownloadTrack(cctx, c, lib, tagged, Config{Format: format.FLAC16, FFmpeg: ff}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	for _, f := range walk(root) {
		if !strings.HasSuffix(f, ".part") && !strings.HasSuffix(f, ".src") {
			t.Fatalf("left: %v", f)
		}
	}
}

func walk(root string) []string {
	var out []string
	filepath.Walk(root, func(p string, i os.FileInfo, _ error) error {
		if i != nil && !i.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestDirectSearchErrorSkipped(t *testing.T) {
	c, fk, _ := setup(t)
	fk.NotFound["deezer"] = true
	ne := &fakeSource{name: "netease", err: errors.New("boom")}
	r, err := DownloadTrack(ctx, c, &placer{dir: t.TempDir()}, track, Config{Format: format.FLAC16, Direct: map[string]direct.Source{"netease": ne}}, nil)
	if err == nil || r.Reasons[len(r.Reasons)-1] != "netease: search failed" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNeteaseSmallFLACRefused(t *testing.T) {
	c, fk, _ := setup(t)
	fk.NotFound["deezer"] = true
	ne := hit("netease", track.Title, track.Artist)
	ne.body = flacWith(5000, 16, 44100)
	r, err := DownloadTrack(ctx, c, &placer{dir: t.TempDir()}, track, Config{Format: format.FLAC16, Direct: map[string]direct.Source{"netease": ne}}, nil)
	if err == nil || r.Reasons[len(r.Reasons)-1] != "netease: too small, refused" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestTinyBodyFailsStep(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"tidal": "222"}
	fk.Stream("deezer", "111", []byte("fLaC"), "audio/flac")
	fk.Stream("tidal", "222", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, p, track, cfg16, nil)
	if err != nil || r.Source != "tidal" || r.Reasons[0] != "deezer:lossless: unreadable body" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestReasonsListEveryStep(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"tidal": "222"}
	_, err := DownloadTrack(ctx, c, p, track, cfg16, nil)
	var ns *NoSourceError
	want := []string{"deezer:lossless: not available", "tidal:lossless: not available", "amazon:lossless: needs FFmpeg (not found)", "qobuz:lossless: not available", "netease: not configured"}
	if !errors.As(err, &ns) || strings.Join(ns.Reasons, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", err)
	}
}

func TestALAC16Downconverts(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.Stream("deezer", "111", gen(t, ff, sine, "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "flac"), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.ALAC16, FFmpeg: ff}, nil)
	if err != nil || r.Format != "ALAC 16-bit/48kHz" || !strings.HasSuffix(r.Path, ".m4a") {
		t.Fatalf("%+v %v", r, err)
	}
	if i := probe(t, ff, r.Path); i.Codec != "alac" || i.Bits != 16 || i.SampleRate != 48000 {
		t.Fatalf("%+v", i)
	}
}

// Apple's 24-bit ALAC to ALAC 16-bit: the encoder needs planar 16-bit samples (s16 is refused).
func TestALAC16FromApple24(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"apple": "333"}
	fk.Stream("apple", "333", gen(t, ff, sine, "-ac", "2", "-ar", "88200", "-c:a", "alac", "-sample_fmt", "s32p", "-f", "ipod"), "audio/mp4")
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.ALAC16, FFmpeg: ff, SourceOrder: []string{"apple"}}, nil)
	if err != nil || r.Source != "apple" || r.Format != "ALAC 16-bit/44.1kHz" {
		t.Fatalf("%+v %v", r, err)
	}
	if i := probe(t, ff, r.Path); i.Codec != "alac" || i.Bits != 16 || i.SampleRate != 44100 {
		t.Fatalf("%+v", i)
	}
}

func TestALAC24KeepsDepthAndRefusesSixteen(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": "222", "asin": nil}
	fk.Stream("tidal", "222", gen(t, ff, sine, "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "flac"), "audio/flac")
	cfg := Config{Format: format.ALAC24, FFmpeg: ff, SourceOrder: []string{"tidal"}}
	r, err := DownloadTrack(ctx, c, lib, tagged, cfg, nil)
	if err != nil || r.Format != "ALAC 24-bit/96kHz" {
		t.Fatalf("%+v %v", r, err)
	}
	if i := probe(t, ff, r.Path); i.Codec != "alac" || i.Bits != 24 || i.SampleRate != 96000 {
		t.Fatalf("%+v", i)
	}
	c2, fk2, lib2, _ := libSetup(t)
	fk2.IDsBody = map[string]any{"deezer": nil, "tidal": "222", "asin": nil}
	fk2.Stream("tidal", "222", gen(t, ff, sine, "-ar", "44100", "-sample_fmt", "s16", "-c:a", "flac", "-f", "flac"), "audio/flac")
	_, err = DownloadTrack(ctx, c2, lib2, tagged, cfg, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || !strings.Contains(strings.Join(ns.Reasons, ";"), "only 16-bit, refused") {
		t.Fatalf("a 16-bit body passed as ALAC 24-bit: %v", err)
	}
}

// A Qobuz link's own track id is streamed on the Qobuz step (that exact edition), no id lookup.
func TestQobuzLinkOwnID(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	tr := tagged
	tr.ISRC, tr.DeezerID, tr.Source, tr.QobuzID = "", "", "qobuz", "35615398"
	fk.Stream("qobuz", "35615398", gen(t, ff, sine, "-c:a", "flac", "-f", "flac"), "audio/flac")
	r, err := DownloadTrack(ctx, c, lib, tr, Config{Format: format.FLAC16, FFmpeg: ff}, nil)
	if err != nil || r.Source != "qobuz" || fk.Hits["/go/v1/free/ids"] != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

// QZ-T1: a TIDAL link streams its own track id first in Auto, even when /ids has no Tidal id (a slow Tidal lookup).
func TestTidalLinkOwnID(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	tr := tagged
	tr.DeezerID, tr.Source, tr.TidalID = "", "tidal", "21277660"
	fk.Stream("tidal", "21277660", gen(t, ff, sine, "-ac", "2", "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "mp4"), "audio/mp4")
	r, err := DownloadTrack(ctx, c, lib, tr, Config{Format: format.FLAC24, FFmpeg: ff}, nil)
	if err != nil || r.Source != "tidal" {
		t.Fatalf("%+v %v", r, err)
	}
}

// A Qobuz or Amazon link's service goes first in each quality tier (v2 pinned it); 24-bit steps stay before 16-bit.
func TestLinkFirst(t *testing.T) {
	steps := format.Ladder(format.FLAC24, format.Options{Allow16: true})
	lab := func(ss []format.Step) string {
		var o []string
		for _, s := range ss {
			o = append(o, s.Service+":"+s.Quality)
		}
		return strings.Join(o, " ")
	}
	for _, c := range []struct {
		tr   meta.Track
		want string
	}{
		{meta.Track{Source: "qobuz", QobuzID: "1"}, "qobuz:hires tidal:hires amazon:hires qobuz:lossless deezer:lossless tidal:lossless amazon:lossless netease:"},
		{meta.Track{Source: "amazon", AmazonASIN: "B000000001"}, "amazon:hires tidal:hires qobuz:hires amazon:lossless deezer:lossless tidal:lossless qobuz:lossless netease:"},
		{meta.Track{Source: "tidal", TidalID: "1"}, "tidal:hires qobuz:hires amazon:hires tidal:lossless deezer:lossless amazon:lossless qobuz:lossless netease:"},
		{meta.Track{Source: "qobuz"}, lab(steps)},
		{meta.Track{Source: "spotify"}, lab(steps)},
	} {
		if got := lab(linkFirst(steps, c.tr)); got != c.want {
			t.Errorf("%s: %s, want %s", c.tr.Source, got, c.want)
		}
	}
}

// QZ-Q1: Auto takes the best master the sources reported, not the first 24-bit step; unknown keeps the ladder place.
func TestBestMaster(t *testing.T) {
	steps := format.Ladder(format.FLAC24, format.Options{Allow16: true})
	lab := func(ss []format.Step) string {
		var o []string
		for _, s := range ss {
			o = append(o, s.Service+":"+s.Quality)
		}
		return strings.Join(o, " ")
	}
	m := func(b, r int) freelane.Master { return freelane.Master{Bits: b, Rate: r} }
	tail := " deezer:lossless tidal:lossless amazon:lossless qobuz:lossless netease:"
	for _, c := range []struct {
		q    map[string]freelane.Master
		want string
	}{
		{nil, "tidal:hires qobuz:hires amazon:hires" + tail},
		{map[string]freelane.Master{"tidal": m(24, 192000), "qobuz": m(24, 88200), "amazon": m(24, 48000)}, "tidal:hires qobuz:hires amazon:hires" + tail},
		{map[string]freelane.Master{"tidal": m(24, 48000), "qobuz": m(24, 96000), "amazon": m(24, 192000)}, "amazon:hires qobuz:hires tidal:hires" + tail},
		{map[string]freelane.Master{"tidal": m(16, 44100), "qobuz": m(24, 96000)}, "qobuz:hires tidal:hires amazon:hires" + tail},
		{map[string]freelane.Master{"tidal": m(24, 0), "amazon": m(24, 48000)}, "tidal:hires qobuz:hires amazon:hires" + tail}, // rate unknown: tie
		{map[string]freelane.Master{"qobuz": m(24, 96000), "amazon": m(24, 192000)}, "tidal:hires amazon:hires qobuz:hires" + tail},
	} {
		if got := lab(bestMaster(steps, c.q)); got != c.want {
			t.Errorf("%v: %s, want %s", c.q, got, c.want)
		}
	}
	if got := lab(bestMaster(linkFirst(steps, meta.Track{Source: "qobuz", QobuzID: "1"}),
		map[string]freelane.Master{"tidal": m(24, 192000), "qobuz": m(24, 44100)})); !strings.HasPrefix(got, "tidal:hires qobuz:hires") {
		t.Errorf("a better TIDAL master beats the Qobuz link's own edition: %s", got)
	}
}

func TestAutoDownloadsBestMaster(t *testing.T) {
	ff := needFF(t)
	c, fk, lib, _ := libSetup(t)
	fk.IDsBody = map[string]any{"tidal": "222", "qobuz": "444", "asin": "B000000001", "quality": map[string]any{
		"tidal": map[string]any{"bit_depth": 24, "sample_rate": 48000}, "qobuz": map[string]any{"bit_depth": 24, "sample_rate": 96000},
		"amazon": map[string]any{"bit_depth": 24, "sample_rate": 44100}}}
	body := gen(t, ff, sine, "-ar", "96000", "-sample_fmt", "s32", "-c:a", "flac", "-f", "flac")
	for _, s := range [][2]string{{"tidal", "222"}, {"qobuz", "444"}, {"amazon", "B000000001"}} {
		fk.Stream(s[0], s[1], body, "audio/flac")
	}
	r, err := DownloadTrack(ctx, c, lib, tagged, Config{Format: format.FLAC24, FFmpeg: ff}, nil)
	if err != nil || r.Source != "qobuz" || fk.Hits["/go/v1/free/stream/tidal/222"] != 0 || fk.Hits["/go/v1/free/ids"] != 1 {
		t.Fatalf("%+v %v hits %v", r, err, fk.Hits)
	}
}
