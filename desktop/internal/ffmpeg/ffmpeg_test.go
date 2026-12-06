package ffmpeg

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func need(t *testing.T) string {
	t.Helper()
	p, err := Find()
	if err != nil {
		t.Skip("ffmpeg not found: " + err.Error())
	}
	return p
}

// gen makes a sine fixture with extra ffmpeg output args.
func gen(t *testing.T, ff, name string, secs int, args ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	a := append([]string{"-nostdin", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=" + itoa(secs)}, args...)
	a = append(a, out)
	if b, err := exec.Command(ff, a...).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v\n%s", err, b)
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }

func probe(t *testing.T, ff, p string) Info {
	t.Helper()
	i, err := Probe(context.Background(), ff, p)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func noTmp(t *testing.T, out string) {
	t.Helper()
	for _, p := range []string{out, out + ".tmp"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s exists", p)
		}
	}
}

func TestFlacDownconvert(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "a.flac", 3, "-c:a", "flac", "-sample_fmt", "s32", "-ar", "96000")
	if i := probe(t, ff, in); i.Bits != 24 || i.SampleRate != 96000 {
		t.Fatalf("fixture %+v", i)
	}
	out := filepath.Join(t.TempDir(), "o.flac")
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "flac", SampleFmt: "s16", Rate: 48000, Muxer: "flac",
		Tags: TagsFor(meta.Track{Title: "Song", Version: "Live", Artist: "Art", Album: "Alb"})}); err != nil {
		t.Fatal(err)
	}
	if i := probe(t, ff, out); i.Bits != 16 || i.SampleRate != 48000 || i.Codec != "flac" {
		t.Fatalf("%+v", i)
	}
	b, err := exec.Command(ff, "-hide_banner", "-i", out, "-f", "ffmetadata", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"title=Song", "version=Live", "artist=Art", "album=Alb"} {
		if !strings.Contains(strings.ToLower(string(b)), strings.ToLower(w)) {
			t.Fatalf("missing %q in: %s", w, b)
		}
	}
}

func TestAlac(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "a.flac", 2, "-c:a", "flac")
	out := filepath.Join(t.TempDir(), "o.m4a")
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "alac", Muxer: "ipod"}); err != nil {
		t.Fatal(err)
	}
	if i := probe(t, ff, out); i.Codec != "alac" {
		t.Fatalf("%+v", i)
	}
}

func TestMp3320(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "a.flac", 3, "-c:a", "flac")
	out := filepath.Join(t.TempDir(), "o.mp3")
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "libmp3lame", Kbps: 320, Muxer: "mp3"}); err != nil {
		t.Fatal(err)
	}
	if i := probe(t, ff, out); i.Codec != "mp3" || i.Kbps < 300 || i.Kbps > 330 {
		t.Fatalf("%+v", i)
	}
}

func TestAacToMp3At128(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "a.m4a", 3, "-c:a", "aac", "-b:a", "128k")
	out := filepath.Join(t.TempDir(), "o.mp3")
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "libmp3lame", Kbps: 128, Muxer: "mp3"}); err != nil {
		t.Fatal(err)
	}
	if i := probe(t, ff, out); i.Kbps < 118 || i.Kbps > 140 {
		t.Fatalf("%+v", i)
	}
}

func TestOpusCopy(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "a.webm", 2, "-c:a", "libopus", "-b:a", "96k")
	out := filepath.Join(t.TempDir(), "o.opus")
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "copy", Muxer: "opus"}); err != nil {
		t.Fatal(err)
	}
	if i := probe(t, ff, out); i.Codec != "opus" {
		t.Fatalf("%+v", i)
	}
}

func TestTagsRoundTrip(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "a.flac", 1, "-c:a", "flac")
	out := filepath.Join(t.TempDir(), "o.flac")
	title := `-He said "hi"; Ünï ☃`
	tags := TagsFor(meta.Track{Title: title, Artist: "A", Artists: []string{"A", "B"}, Album: "Al", AlbumArtist: "AA", ISRC: "USX", ReleaseDate: "2020-01-02", TrackNumber: 3, DiscNumber: 1})
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "copy", Muxer: "flac", Tags: tags}); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command(ff, "-hide_banner", "-i", out, "-f", "ffmetadata", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	// ffmetadata escapes = ; # \ and newline with a backslash.
	for _, w := range []string{`title=-He said "hi"\; Ünï ☃`, `artist=A\; B`, "album=Al", "ISRC=USX", "track=3"} {
		if !strings.Contains(strings.ToLower(s), strings.ToLower(w)) {
			t.Fatalf("missing %q in:\n%s", w, s)
		}
	}
}

func TestBadInput(t *testing.T) {
	ff := need(t)
	d := t.TempDir()
	in := filepath.Join(d, "bad.flac")
	os.WriteFile(in, []byte("not audio"), 0o644)
	out := filepath.Join(d, "o.flac")
	if err := Run(context.Background(), ff, Job{In: in, Out: out, Codec: "flac", Muxer: "flac"}); err == nil {
		t.Fatal("want error")
	}
	noTmp(t, out)
}

func TestCancel(t *testing.T) {
	ff := need(t)
	in := gen(t, ff, "long.flac", 600, "-c:a", "flac")
	out := filepath.Join(t.TempDir(), "o.mp3")
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	err := Run(ctx, ff, Job{In: in, Out: out, Codec: "libmp3lame", Kbps: 320, Muxer: "mp3"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v (after %v)", err, time.Since(start))
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("cancel too slow")
	}
	noTmp(t, out)
}

func TestFindFallsThrough(t *testing.T) {
	need(t)
	t.Setenv("ANTRA_FFMPEG", filepath.Join(t.TempDir(), "missing.exe"))
	if p, err := Find(); err != nil || p == "" {
		t.Fatalf("%q %v", p, err)
	}
}

func capsFrom(t *testing.T, set string) Caps {
	t.Helper()
	rd := func(n string) map[string]bool {
		b, err := os.ReadFile(filepath.Join("testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		return parseList(string(b))
	}
	return Caps{rd("encoders_" + set + ".txt"), rd("muxers_" + set + ".txt"), rd("demuxers.txt")}
}

func TestCapabilitiesParse(t *testing.T) {
	g := capsFrom(t, "go")
	if g.Can("flac", "flac") || g.Can("alac", "ipod") {
		t.Error("go set must lack flac and alac")
	}
	for _, p := range [][2]string{{"libmp3lame", "mp3"}, {"aac", "ipod"}, {"libopus", "opus"}, {"pcm_f32le", "wav"}} {
		if !g.Can(p[0], p[1]) {
			t.Errorf("go set: Can(%s,%s) = false", p[0], p[1])
		}
	}
	l := capsFrom(t, "lossless")
	for _, p := range [][2]string{{"flac", "flac"}, {"alac", "ipod"}, {"libmp3lame", "mp3"}} {
		if !l.Can(p[0], p[1]) {
			t.Errorf("lossless set: Can(%s,%s) = false", p[0], p[1])
		}
	}
	if l.Can("flac", "nope") || !l.Demuxers["mp4"] || !l.Demuxers["flac"] {
		t.Error("codec/muxer must both match; demuxer aliases split")
	}
}

func TestCapabilitiesRealCached(t *testing.T) {
	ff := need(t)
	c, err := Capabilities(context.Background(), ff)
	if err != nil || !c.Encoders["aac"] {
		t.Fatalf("%v %v", c.Encoders["aac"], err)
	}
	if c2, _ := Capabilities(context.Background(), ff); len(c2.Encoders) != len(c.Encoders) {
		t.Error("cache differs")
	}
	if _, err := Capabilities(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("missing binary must error")
	}
}
