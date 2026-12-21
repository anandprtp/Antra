// Package ffmpeg runs the bundled or installed FFmpeg for remux, convert and tag.
package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/anandprtp/Antra/desktop/internal/bundled"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var ErrNotFound = errors.New("ffmpeg not found")

// Find returns ANTRA_FFMPEG, then an ffmpeg next to the app, then the one inside Antra.exe, then PATH.
func Find() (string, error) {
	if p := os.Getenv("ANTRA_FFMPEG"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	if p := bundled.Path(name); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	return "", ErrNotFound
}

type Info struct {
	Codec                  string
	Kbps, SampleRate, Bits int
	Seconds                float64 // container duration; 0 = not reported
}

var (
	streamRe  = regexp.MustCompile(`Stream #\S+: Audio: (\w+)[^,\n]*(?:, (\d+) Hz)?(.*)`)
	bitsRe    = regexp.MustCompile(`\((\d+) bit\)`)
	fmtRe     = regexp.MustCompile(`\b(?:s|u)(16|24|32)p?\b`)
	streamKb  = regexp.MustCompile(`(\d+) kb/s`)
	containKb = regexp.MustCompile(`Duration:.*bitrate: (\d+) kb/s`)
	durRe     = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)
)

// Probe reads the first audio stream with `ffmpeg -i`.
func Probe(ctx context.Context, ff, in string) (Info, error) {
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-nostdin", "-i", in)
	hide(cmd)
	var se bytes.Buffer
	cmd.Stderr = &se
	_ = cmd.Run() // exits 1 with no output file; the text is what matters
	txt := se.String()
	m := streamRe.FindStringSubmatch(txt)
	if m == nil {
		return Info{}, fmt.Errorf("ffmpeg: no audio stream in %s", filepath.Base(in))
	}
	i := Info{Codec: strings.ToLower(m[1])}
	i.SampleRate, _ = strconv.Atoi(m[2])
	rest := m[3]
	if b := bitsRe.FindStringSubmatch(rest); b != nil {
		i.Bits, _ = strconv.Atoi(b[1])
	} else if f := fmtRe.FindStringSubmatch(rest); f != nil {
		i.Bits, _ = strconv.Atoi(f[1])
	}
	if k := streamKb.FindStringSubmatch(rest); k != nil {
		i.Kbps, _ = strconv.Atoi(k[1])
	} else if k := containKb.FindStringSubmatch(txt); k != nil {
		i.Kbps, _ = strconv.Atoi(k[1])
	}
	if d := durRe.FindStringSubmatch(txt); d != nil {
		h, _ := strconv.Atoi(d[1])
		m, _ := strconv.Atoi(d[2])
		s, _ := strconv.ParseFloat(d[3], 64)
		i.Seconds = float64(h*3600+m*60) + s
	}
	return i, nil
}

type Job struct {
	In, Out   string
	Codec     string // "copy", "flac", "alac", "aac", "libmp3lame", "libopus"
	Kbps      int
	SampleFmt string
	Rate      int
	Muxer     string // "flac", "ipod", "opus", "mp3"
	Tags      map[string]string
}

// capped keeps the last 64 KB written.
type capped struct{ b []byte }

func (c *capped) Write(p []byte) (int, error) {
	c.b = append(c.b, p...)
	if len(c.b) > 64<<10 {
		c.b = c.b[len(c.b)-64<<10:]
	}
	return len(p), nil
}

// Run converts j.In to j.Out through Out+".tmp"; Out only appears on success.
func Run(ctx context.Context, ff string, j Job) error {
	tmp := j.Out + ".tmp"
	args := []string{"-hide_banner", "-nostdin", "-y", "-i", j.In, "-map", "0:a:0", "-map_metadata", "-1", "-c:a", j.Codec}
	if j.Codec != "copy" && j.Kbps > 0 {
		args = append(args, "-b:a", strconv.Itoa(j.Kbps)+"k")
	}
	if j.SampleFmt != "" {
		args = append(args, "-sample_fmt", j.SampleFmt)
	}
	if j.Rate > 0 {
		args = append(args, "-ar", strconv.Itoa(j.Rate))
	}
	keys := make([]string, 0, len(j.Tags))
	for k := range j.Tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-metadata", k+"="+j.Tags[k])
	}
	if j.Muxer == "ipod" {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, "-f", j.Muxer, tmp)
	cmd := exec.CommandContext(ctx, ff, args...)
	hide(cmd)
	var se capped
	cmd.Stderr = &se
	err := cmd.Run()
	if err == nil {
		if err = os.Rename(tmp, j.Out); err == nil {
			return nil
		}
	}
	os.Remove(tmp)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	lines := strings.Split(strings.TrimSpace(string(se.b)), "\n")
	return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(lines[len(lines)-1]))
}

// TagsFor maps a track to ffmpeg metadata keys.
func TagsFor(t meta.Track) map[string]string {
	artist := t.Artist
	if len(t.Artists) > 0 {
		artist = strings.Join(t.Artists, "; ")
	}
	m := map[string]string{"title": t.Title, "version": t.Version, "artist": artist, "album": t.Album, "album_artist": t.AlbumArtist, "ISRC": t.ISRC, "date": t.ReleaseDate}
	if m["date"] == "" && t.Year > 0 {
		m["date"] = strconv.Itoa(t.Year)
	}
	if t.TrackNumber > 0 {
		m["track"] = strconv.Itoa(t.TrackNumber)
	}
	if t.DiscNumber > 0 {
		m["disc"] = strconv.Itoa(t.DiscNumber)
	}
	for k, v := range m {
		if v == "" {
			delete(m, k)
		}
	}
	return m
}

// Caps lists what one FFmpeg build can encode, mux and demux.
type Caps struct{ Encoders, Muxers, Demuxers map[string]bool }

// Can reports whether the build has the encoder codec and the muxer.
func (c Caps) Can(codec, muxer string) bool { return c.Encoders[codec] && c.Muxers[muxer] }

// parseList reads `ffmpeg -encoders|-muxers|-demuxers`: names follow the dashed separator line, after a flags column.
func parseList(txt string) map[string]bool {
	m := map[string]bool{}
	past := false
	for _, l := range strings.Split(txt, "\n") {
		f := strings.Fields(l)
		if len(f) == 1 && strings.Trim(f[0], "-") == "" {
			past = true
			continue
		}
		if !past || len(f) < 2 {
			continue
		}
		for _, n := range strings.Split(f[1], ",") { // demuxers list aliases: mov,mp4,m4a
			m[n] = true
		}
	}
	return m
}

var (
	capsMu    sync.Mutex
	capsCache = map[string]Caps{}
)

// Capabilities asks the FFmpeg at path once and remembers the answer per path.
func Capabilities(ctx context.Context, path string) (Caps, error) {
	capsMu.Lock()
	defer capsMu.Unlock()
	if c, ok := capsCache[path]; ok {
		return c, nil
	}
	var lists [3]map[string]bool
	for i, flag := range []string{"-encoders", "-muxers", "-demuxers"} {
		cmd := exec.CommandContext(ctx, path, "-hide_banner", flag)
		hide(cmd)
		out, err := cmd.Output()
		if err != nil {
			return Caps{}, fmt.Errorf("ffmpeg %s: %w", flag, err)
		}
		lists[i] = parseList(string(out))
	}
	c := Caps{lists[0], lists[1], lists[2]}
	capsCache[path] = c
	return c, nil
}
