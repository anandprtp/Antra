package analyzer

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/loudness"
)

func needFF(t *testing.T) string {
	t.Helper()
	ff, err := ffmpeg.Find()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	return ff
}

// writeFloatWAV writes planar float samples as a 32-bit float WAV.
func writeFloatWAV(t *testing.T, path string, rate int, ch [][]float64) {
	t.Helper()
	n, c := len(ch[0]), len(ch)
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + n*c*4))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(3))
	w(uint16(c))
	w(uint32(rate))
	w(uint32(rate * c * 4))
	w(uint16(c * 4))
	w(uint16(32))
	b.WriteString("data")
	w(uint32(n * c * 4))
	for i := 0; i < n; i++ {
		for k := 0; k < c; k++ {
			w(float32(ch[k][i]))
		}
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// toFLAC encodes a float WAV to 24-bit FLAC (24-bit keeps the quantisation floor far below the codec floor).
func toFLAC(t *testing.T, ff, wav string) string {
	t.Helper()
	out := wav + ".flac"
	if b, err := exec.Command(ff, "-y", "-v", "error", "-i", wav, "-c:a", "flac", "-sample_fmt", "s32", out).CombinedOutput(); err != nil {
		t.Skipf("cannot encode FLAC: %v %s", err, b)
	}
	return out
}

// noise is full-band white noise peaking just under 0 dBFS, 2^19 samples.
func noise(seed int64) []float64 {
	r := rand.New(rand.NewSource(seed))
	x := make([]float64, 1<<19)
	for i := range x {
		x[i] = (r.Float64()*2 - 1) * 0.999
	}
	return x
}

// brickWall zeroes every bin above hz (done in Go, so the fixture's cutoff is exact).
func brickWall(x []float64, rate int, hz float64) []float64 {
	n := len(x)
	re, im := append([]float64(nil), x...), make([]float64, n)
	fft(re, im)
	cut := int(hz / float64(rate) * float64(n))
	for b := cut + 1; b < n-cut; b++ {
		re[b], im[b] = 0, 0
	}
	for i := range im { // inverse FFT via conjugation
		im[i] = -im[i]
	}
	fft(re, im)
	peak := 0.0
	for i := range re {
		re[i] /= float64(n)
		peak = math.Max(peak, math.Abs(re[i]))
	}
	for i := range re {
		re[i] *= 0.999 / peak
	}
	return re
}

func TestFFTCorrectness(t *testing.T) {
	const n, sr, tone = 1024, 48000.0, 3000.0
	re, im := make([]float64, n), make([]float64, n)
	for i := range re {
		re[i] = math.Sin(2 * math.Pi * tone * float64(i) / sr)
	}
	fft(re, im)
	best, bm := 0, 0.0
	for b := 1; b < n/2; b++ {
		if m := re[b]*re[b] + im[b]*im[b]; m > bm {
			bm, best = m, b
		}
	}
	if got := float64(best) * sr / n; math.Abs(got-tone) > sr/n {
		t.Fatalf("FFT peak %.1f Hz, want %.1f", got, tone)
	}
}

func TestFullBandNoiseLossless(t *testing.T) {
	ff := needFF(t)
	dir := t.TempDir()
	wav := filepath.Join(dir, "noise.wav")
	writeFloatWAV(t, wav, 44100, [][]float64{noise(1), noise(2)})
	r, err := Analyze(context.Background(), ff, toFLAC(t, ff, wav))
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "lossless" || r.CutoffHz < 21000 {
		t.Fatalf("verdict %s cutoff %d, want lossless near 22050", r.Verdict, r.CutoffHz)
	}
	if r.Codec != "flac" || r.SampleRate != 44100 || r.Channels != 2 || r.Truncated {
		t.Fatalf("facts %+v", r)
	}
	if r.PeakDB > 0 || r.PeakDB < -0.1 {
		t.Fatalf("peak %.2f dB, want ~0", r.PeakDB)
	}
}

func TestLowPass16kLikelyLossy(t *testing.T) {
	ff := needFF(t)
	wav := filepath.Join(t.TempDir(), "lp.wav")
	writeFloatWAV(t, wav, 44100, [][]float64{brickWall(noise(3), 44100, 16000)})
	r, err := Analyze(context.Background(), ff, toFLAC(t, ff, wav))
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "likely_lossy" || r.CutoffHz < 15500 || r.CutoffHz > 16500 || r.EncoderGuess == "" {
		t.Fatalf("verdict %s cutoff %d guess %q, want likely_lossy 15.5-16.5 kHz", r.Verdict, r.CutoffHz, r.EncoderGuess)
	}
}

func TestSineLevels(t *testing.T) {
	ff := needFF(t)
	const rate = 48000
	amp := math.Pow(10, -20.0/20)
	x := make([]float64, rate*10)
	for i := range x {
		x[i] = amp * math.Sin(2*math.Pi*1000*float64(i)/rate)
	}
	wav := filepath.Join(t.TempDir(), "sine.wav")
	writeFloatWAV(t, wav, rate, [][]float64{x, x})
	f := toFLAC(t, ff, wav)
	r, err := Analyze(context.Background(), ff, f)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(r.RMSDB+23.01) > 0.2 || math.Abs(r.PeakDB+20) > 0.1 || math.Abs(r.TruePeakDB+20) > 0.2 {
		t.Fatalf("rms %.3f peak %.3f tp %.3f", r.RMSDB, r.PeakDB, r.TruePeakDB)
	}
	pcm, err := loudness.DecodeWAV(context.Background(), ff, f, MaxDecode, MaxPCMBytes)
	if err != nil {
		t.Fatal(err)
	}
	want, ok := loudness.Integrated(loudness.FromPCM(pcm.Ch, pcm.Rate))
	if !ok || math.Abs(r.LUFSI-want) > 1e-9 {
		t.Fatalf("LUFS-I %.4f, loudness.Integrated %.4f", r.LUFSI, want)
	}
	if r.LRA > 0.5 {
		t.Fatalf("LRA of a steady sine %.2f, want ~0", r.LRA)
	}
	if math.Abs(r.DurationS-10) > 0.01 {
		t.Fatalf("duration %.3f", r.DurationS)
	}
}

// TestLRA: 15 s at -20 dBFS then 15 s at -30 dBFS spans about 10 LU.
func TestLRA(t *testing.T) {
	const rate = 48000
	x := make([]float32, rate*30)
	for i := range x {
		a := math.Pow(10, -20.0/20)
		if i >= rate*15 {
			a = math.Pow(10, -30.0/20)
		}
		x[i] = float32(a * math.Sin(2*math.Pi*1000*float64(i)/rate))
	}
	if got := lraOf([][]float32{x}, rate); math.Abs(got-10) > 1 {
		t.Fatalf("LRA %.2f, want ~10", got)
	}
}

// TestTruePeakOver: an inter-sample over (a sine at fs/4 sampled off its crest) reads above the sample peak.
func TestTruePeakOver(t *testing.T) {
	x := make([]float32, 4096)
	for i := range x {
		x[i] = float32(math.Sin(math.Pi/2*float64(i) + math.Pi/4))
	}
	sp := 0.0
	for _, v := range x {
		sp = math.Max(sp, math.Abs(float64(v)))
	}
	tp := truePeak(x, sp)
	if dbOf(tp)-dbOf(sp) < 2.5 { // true crest is 1.0, samples are at 0.707 (-3 dB)
		t.Fatalf("true peak %.2f dB vs sample %.2f dB", dbOf(tp), dbOf(sp))
	}
}

func TestBadInputs(t *testing.T) {
	ff := needFF(t)
	dir := t.TempDir()
	text := filepath.Join(dir, "notes.flac")
	os.WriteFile(text, []byte("this is not audio at all\n"), 0o644)
	empty := filepath.Join(dir, "empty.flac")
	os.WriteFile(empty, nil, 0o644)
	wav := filepath.Join(dir, "n.wav")
	writeFloatWAV(t, wav, 44100, [][]float64{noise(4)})
	full, _ := os.ReadFile(toFLAC(t, ff, wav))
	cut := filepath.Join(dir, "cut.flac")
	os.WriteFile(cut, full[:2000], 0o644)
	for _, p := range []string{text, empty, cut, filepath.Join(dir, "missing.flac")} {
		if _, err := Analyze(context.Background(), ff, p); err == nil {
			t.Errorf("%s: no error", filepath.Base(p))
		}
	}
}

func TestSpectrogramBounds(t *testing.T) {
	for _, c := range []struct {
		rate int
		secs float64
	}{{8000, 0.6}, {44100, 3}, {48000, 200}, {192000, 30}, {44100, 600}} {
		mono := make([]float32, int(float64(c.rate)*c.secs))
		for i := range mono {
			mono[i] = float32(math.Sin(float64(i)))
		}
		s, err := analyseSpectrum(mono, c.rate)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if len(s.spec.Cols) == 0 || len(s.spec.Cols) > MaxCols {
			t.Fatalf("%+v: %d columns", c, len(s.spec.Cols))
		}
		for _, col := range s.spec.Cols {
			if len(col) == 0 || len(col) > MaxRows {
				t.Fatalf("%+v: column of %d rows", c, len(col))
			}
		}
		if s.spec.MaxHz != c.rate/2 || math.Abs(s.spec.Seconds-c.secs) > 0.01 {
			t.Fatalf("%+v: axis %+v", c, s.spec.MaxHz)
		}
	}
	if _, err := analyseSpectrum(make([]float32, 100), 44100); err == nil {
		t.Fatal("too-short audio did not error")
	}
}

// Ported from spectrum_test.go: a resampled 48 -> 96 kHz file has a steep wall at 24 kHz but is not lossy.
func TestHiResNotCalledLossy(t *testing.T) {
	ff := needFF(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "src.wav")
	writeFloatWAV(t, src, 48000, [][]float64{noise(5)})
	up := filepath.Join(dir, "up96.flac")
	if b, err := exec.Command(ff, "-y", "-v", "error", "-i", src, "-ar", "96000", "-c:a", "flac", "-sample_fmt", "s32", up).CombinedOutput(); err != nil {
		t.Skipf("resample: %v %s", err, b)
	}
	r, err := Analyze(context.Background(), ff, up)
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict == "likely_lossy" {
		t.Fatalf("upsampled hi-res judged lossy (cutoff %d)", r.CutoffHz)
	}
	t.Logf("96 kHz from 48 kHz: verdict %s cutoff %d conf %.2f", r.Verdict, r.CutoffHz, r.CutoffConfidence)
}

// Ported: a gentle 2-pole roll-off never lands in a digital floor and must not be called lossy.
func TestGentleRollOffNotCalledLossy(t *testing.T) {
	ff := needFF(t)
	out := filepath.Join(t.TempDir(), "gentle.flac")
	if b, err := exec.Command(ff, "-y", "-v", "error", "-f", "lavfi", "-i", "anoisesrc=d=12:c=white:r=48000",
		"-af", "lowpass=f=15000:poles=2", "-c:a", "flac", "-sample_fmt", "s32", out).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg cannot build the fixture: %v %s", err, b)
	}
	r, err := Analyze(context.Background(), ff, out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict == "likely_lossy" {
		t.Fatalf("gentle roll-off judged lossy (cutoff %d)", r.CutoffHz)
	}
}

// Ported: real LAME encodes with a pinned low-pass land near their cutoff and read as lossy.
func TestRealEncoders(t *testing.T) {
	ff := needFF(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "src.wav")
	writeFloatWAV(t, src, 48000, [][]float64{noise(6)})
	for _, c := range []struct{ kbps, cutoff int }{{128, 15000}, {320, 19000}} {
		out := filepath.Join(dir, "lp.mp3")
		if b, err := exec.Command(ff, "-y", "-v", "error", "-i", src, "-c:a", "libmp3lame", "-b:a",
			strconv.Itoa(c.kbps)+"k", "-cutoff", strconv.Itoa(c.cutoff), out).CombinedOutput(); err != nil {
			t.Skipf("no libmp3lame: %v %s", err, b)
		}
		r, err := Analyze(context.Background(), ff, out)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(float64(r.CutoffHz-c.cutoff)) > 1800 || r.Verdict != "likely_lossy" {
			t.Errorf("mp3 %dk: cutoff %d verdict %s, want ~%d likely_lossy", c.kbps, r.CutoffHz, r.Verdict, c.cutoff)
		}
	}
}

// TestUpsampledVerdict: 96 kHz audio that stops dead at 22.05 kHz is an upsampled CD source, not lossy;
// the same file stopping at 16 kHz is lossy (a lossy file upsampled), and full-band 96 kHz noise is lossless.
func TestUpsampledVerdict(t *testing.T) {
	const rate = 96000
	for _, c := range []struct {
		wall float64
		want string
	}{{22050, "upsampled"}, {16000, "likely_lossy"}, {0, "lossless"}} {
		x := noise(7)
		if c.wall > 0 {
			x = brickWall(x, rate, c.wall)
		}
		f := make([]float32, len(x))
		for i, v := range x {
			f[i] = float32(v)
		}
		r, err := fromPCM(loudness.PCM{Rate: rate, Ch: [][]float32{f}})
		if err != nil {
			t.Fatal(err)
		}
		if r.Verdict != c.want {
			t.Errorf("wall %.0f: verdict %s cutoff %d, want %s", c.wall, r.Verdict, r.CutoffHz, c.want)
		}
	}
}

// sineLevels is a 1 kHz sine whose level switches between the given dBFS values every seg seconds.
func sineLevels(rate int, secs, seg float64, levels ...float64) []float32 {
	x := make([]float32, int(float64(rate)*secs))
	for i := range x {
		l := levels[int(float64(i)/float64(rate)/seg)%len(levels)]
		x[i] = float32(math.Pow(10, l/20) * math.Sin(2*math.Pi*1000*float64(i)/float64(rate)))
	}
	return x
}

// TestLRAShortTermWindow: by hand, 10 s at -20 then 10 s at -30 dBFS spans 10 LU; a level that
// flips every 1.5 s puts exactly 1.5 s of each in every 3 s window, so the short-term level is
// constant and the range is ~0 (a window of any other length would see it swing).
func TestLRAShortTermWindow(t *testing.T) {
	const rate = 48000
	if got := lraOf([][]float32{sineLevels(rate, 20, 10, -20, -30)}, rate); math.Abs(got-10) > 0.5 {
		t.Fatalf("10 s / 10 s: LRA %.2f, want ~10", got)
	}
	if got := lraOf([][]float32{sineLevels(rate, 30, 1.5, -20, -30)}, rate); got > 0.3 {
		t.Fatalf("1.5 s flips: LRA %.2f, want ~0 for exact 3 s windows", got)
	}
}
