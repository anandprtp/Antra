package job

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/media"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
	goflac "github.com/go-flac/go-flac"
)

// refusal is a step that fetched fine but cannot give this format; why is user-facing.
type refusal struct {
	why string
	err error
}

func (r *refusal) Error() string {
	if r.err != nil {
		return r.why + ": " + r.err.Error()
	}
	return r.why
}

func refuse(why string, err error) error { return &refusal{why, err} }

// runFF is ffmpeg.Run and probeFF ffmpeg.Probe; vars so tests can force failures and odd probes.
var (
	runFF   = ffmpeg.Run
	probeFF = ffmpeg.Probe
)

// encoders per output format: FFmpeg encoder, muxer, configured bitrate, and the codec name Probe reports.
var encoders = map[format.Format]struct {
	codec, muxer string
	kbps         int
	probe        string
}{
	format.FLAC:   {"flac", "flac", 0, "flac"},
	format.FLAC24: {"flac", "flac", 0, "flac"},
	format.FLAC16: {"flac", "flac", 0, "flac"},
	format.ALAC:   {"alac", "ipod", 0, "alac"},
	format.ALAC24: {"alac", "ipod", 0, "alac"},
	format.ALAC16: {"alac", "ipod", 0, "alac"},
	format.AAC:    {"aac", "ipod", 256, "aac"},
	format.MP3:    {"libmp3lame", "mp3", 320, "mp3"},
	format.Opus:   {"libopus", "opus", 160, "opus"},
}

var lossyNames = map[format.Format]string{format.AAC: "AAC", format.MP3: "MP3", format.Opus: "Opus"}

// capKbps is QLABEL-2: the first standard rate not below the source (minus 4), never above conf.
func capKbps(conf, src int) int {
	if src <= 0 {
		return conf
	}
	for _, k := range []int{48, 64, 96, 128, 160, 192, 224, 256, 320} {
		if k >= src-4 {
			return min(k, conf)
		}
	}
	return conf
}

func losslessLabel(name string, bits, rate int) string {
	s := name
	if bits > 0 {
		s += " " + strconv.Itoa(bits) + "-bit"
	}
	if rate > 0 {
		sep := " "
		if bits > 0 {
			sep = "/"
		}
		s += sep + strconv.FormatFloat(float64(rate)/1000, 'f', -1, 64) + "kHz"
	}
	return s
}

func lossyLabel(f format.Format, kbps int) string {
	if kbps <= 0 {
		return lossyNames[f]
	}
	return lossyNames[f] + " " + strconv.Itoa(kbps) + "kbps"
}

// needsDown is the 16-bit rule (FLAC or ALAC 16-bit): more than 16 bits (or unknown) or more than 48 kHz must be converted.
func needsDown(f format.Format, bits, rate int) bool {
	return f.Bits() == 16 && (bits > 16 || bits == 0 || rate > 48000)
}

// only16 is a 24-bit target (FLAC or ALAC) without the 16-bit fallback: a body under 24 bits (or unknown) is refused.
func only16(cfg Config, bits int) error {
	if cfg.Format.Bits() != 24 || cfg.Allow16 {
		return nil
	}
	if bits == 0 {
		return refuse("bit depth unknown, refused", nil)
	}
	if bits < 24 {
		return refuse("only 16-bit, refused", nil)
	}
	return nil
}

func streamInfo(p string) (bits, rate int, secs float64, err error) {
	fh, err := os.Open(p)
	if err != nil {
		return 0, 0, 0, err
	}
	defer fh.Close()
	f, err := goflac.ParseMetadata(fh)
	if err != nil {
		return 0, 0, 0, err
	}
	si, err := f.GetStreamInfo()
	if err != nil {
		return 0, 0, 0, err
	}
	if si.SampleRate > 0 {
		secs = float64(si.SampleCount) / float64(si.SampleRate)
	}
	return si.BitDepth, si.SampleRate, secs, nil
}

// tooShort reports a file far shorter than the release says (a 30 s store preview or a cut-off
// transfer, Known Issue BUG-4), so the source is refused and the next one tried. Unknown lengths
// (0) and short tracks (< 45 s) are never refused.
func tooShort(t meta.Track, secs float64) bool {
	want := float64(t.DurationMs) / 1000
	return want >= 45 && secs > 0 && secs < want*0.75 && want-secs > 10
}

// nominalKbps snaps a measured lossy bitrate to the encoder setting it came from (Apple's
// 256k AAC measures ~266), so a copied file is labelled 256, not 266.
func nominalKbps(k int) int {
	for _, n := range []int{64, 96, 128, 160, 192, 224, 256, 320} {
		if k >= n-n/20 && k <= n+n/20 {
			return n
		}
	}
	return k
}

// prepare turns a fetched part into the file to place: the part itself (raw FLAC for a FLAC
// target) or a converted sibling part+".out", with the output facts naming needs. It returns a
// *refusal, or the context error on cancel.
func prepare(ctx context.Context, cfg Config, t meta.Track, source, part string) (path, label string, o naming.Output, err error) {
	o = naming.Output{Ext: cfg.Format.Ext(), Source: source}
	path, label, bits, rate, kbps, err := prepareFile(ctx, cfg, t, source, part)
	o.Bits, o.Rate, o.Kbps = bits, rate, kbps
	return path, label, o, err
}

func prepareFile(ctx context.Context, cfg Config, t meta.Track, source, part string) (path, label string, obits, orate, okbps int, err error) {
	f := cfg.Format
	enc := encoders[f]
	fh, err := os.Open(part)
	if err != nil {
		return "", "", 0, 0, 0, refuse("unreadable body", err)
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(fh, head)
	st, serr := fh.Stat()
	fh.Close()
	if n < len(head) || serr != nil { // a body this short slipped past Fetch's sniff
		return "", "", 0, 0, 0, refuse("unreadable body", serr)
	}
	kind := media.Sniff(head)
	if kind == media.FLAC && source == "netease" && st.Size() < direct.MinFLACBytes {
		return "", "", 0, 0, 0, refuse("too small, refused", nil)
	}
	if kind == media.FLAC && enc.probe == "flac" { // raw FLAC for a FLAC target: STREAMINFO, no FFmpeg
		bits, rate, secs, err := streamInfo(part)
		if err != nil {
			return "", "", 0, 0, 0, refuse("unreadable body", err)
		}
		if tooShort(t, secs) {
			return "", "", 0, 0, 0, refuse(fmt.Sprintf("only %.0f s of a %d s track (preview or cut-off), refused", secs, t.DurationMs/1000), nil)
		}
		if err := only16(cfg, bits); err != nil {
			return "", "", 0, 0, 0, err
		}
		if !needsDown(f, bits, rate) {
			return part, losslessLabel("FLAC", bits, rate), bits, rate, 0, nil
		}
	}
	if cfg.FFmpeg == "" {
		return "", "", 0, 0, 0, refuse("needs FFmpeg (not found)", nil)
	}
	in, err := probeFF(ctx, cfg.FFmpeg, part)
	if ctx.Err() != nil {
		return "", "", 0, 0, 0, ctx.Err()
	}
	if err != nil {
		return "", "", 0, 0, 0, refuse("unreadable body", err)
	}
	if tooShort(t, in.Seconds) {
		return "", "", 0, 0, 0, refuse(fmt.Sprintf("only %.0f s of a %d s track (preview or cut-off), refused", in.Seconds, t.DurationMs/1000), nil)
	}
	srcLossless := in.Codec == "flac" || in.Codec == "alac"
	j := ffmpeg.Job{In: part, Out: part + ".out", Codec: enc.codec, Muxer: enc.muxer, Tags: ffmpeg.TagsFor(t)}
	switch {
	case f.Lossless():
		if !srcLossless {
			return "", "", 0, 0, 0, refuse("lossy, refused", nil)
		}
		bits, rate := in.Bits, in.SampleRate
		if err := only16(cfg, bits); err != nil {
			return "", "", 0, 0, 0, err
		}
		if needsDown(f, bits, rate) {
			j.Codec = enc.codec
			if bits > 16 || bits == 0 {
				j.SampleFmt, bits = "s16", 16
				if enc.codec == "alac" { // FFmpeg's ALAC encoder refuses s16 ("not supported"): planar only
					j.SampleFmt = "s16p"
				}
			}
			if rate > 48000 {
				j.Rate = 48000
				if rate%44100 == 0 {
					j.Rate = 44100
				}
				rate = j.Rate
			}
		} else if in.Codec == enc.probe {
			j.Codec = "copy"
		}
		obits, orate = bits, rate
		name := "FLAC"
		if enc.probe == "alac" {
			name = "ALAC"
		}
		label = losslessLabel(name, bits, rate)
	case in.Codec == enc.probe:
		k := nominalKbps(in.Kbps)
		j.Codec, label, okbps = "copy", lossyLabel(f, k), k
	case srcLossless:
		j.Kbps, label, okbps = enc.kbps, lossyLabel(f, enc.kbps), enc.kbps
	case source == "youtube" || source == "jiosaavn":
		j.Kbps = capKbps(enc.kbps, in.Kbps)
		shown := j.Kbps
		if in.Kbps > 0 {
			shown = min(shown, in.Kbps) // QLABEL-1
		}
		label, okbps = lossyLabel(f, shown), shown
	default:
		return "", "", 0, 0, 0, refuse("would re-encode lossy, refused", nil)
	}
	if j.Codec != "copy" {
		if c := cfg.memo.capsOf(ctx, cfg.FFmpeg); c != nil && !c.Can(j.Codec, j.Muxer) {
			return "", "", 0, 0, 0, refuse("FFmpeg here cannot do "+j.Codec+" in "+j.Muxer, nil)
		}
	}
	os.Remove(j.Out)
	if err := runFF(ctx, cfg.FFmpeg, j); err != nil {
		if ctx.Err() != nil {
			return "", "", 0, 0, 0, ctx.Err()
		}
		return "", "", 0, 0, 0, refuse("conversion failed", err)
	}
	return j.Out, label, obits, orate, okbps, nil
}
