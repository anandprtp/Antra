// Package loudness measures ReplayGain 2.0 loudness (ITU-R BS.1770-4) in Go
// from the 32-bit float PCM FFmpeg decodes, so it needs no FFmpeg filter.
package loudness

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strings"
	"time"
)

const (
	// ReferenceLUFS is ReplayGain 2.0's reference level.
	ReferenceLUFS = -18.0
	absGate       = -70.0
	relGate       = -10.0
	kOffset       = -0.691
	analyseLimit  = 5 * time.Minute
)

// Measure is one track's momentary loudness per 100 ms gating block (LUFS of a
// 400 ms window, 100 ms hop) and its linear sample peak. Keeping the blocks
// lets an album be gated over the union of its tracks.
type Measure struct {
	Blocks []float64
	Peak   float64
}

// Gain is the ReplayGain adjustment in dB for an integrated loudness.
func Gain(lufs float64) float64 { return ReferenceLUFS - lufs }

func energy(l float64) float64 { return math.Pow(10, (l-kOffset)/10) }
func lufsOf(e float64) float64 { return kOffset + 10*math.Log10(e) }

// Integrated gates the union of every measure's blocks (absolute -70 LUFS,
// then 10 LU below the mean of what survived). ok is false when nothing
// passes: a silent file has no loudness, and a +52 dB gain would be harmful.
func Integrated(ms ...Measure) (lufs float64, ok bool) {
	var passed []float64
	for _, m := range ms {
		for _, b := range m.Blocks {
			if !math.IsNaN(b) && !math.IsInf(b, 0) && b > absGate {
				passed = append(passed, energy(b))
			}
		}
	}
	if len(passed) == 0 {
		return 0, false
	}
	sum := 0.0
	for _, e := range passed {
		sum += e
	}
	rel := lufsOf(sum/float64(len(passed))) + relGate
	sum, n := 0.0, 0
	for _, e := range passed {
		if lufsOf(e) > rel {
			sum += e
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return lufsOf(sum / float64(n)), true
}

type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (q *biquad) step(x float64) float64 { // transposed direct form II
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// kFilters builds the BS.1770 pre-filter (high shelf) and RLB high-pass for
// any sample rate, with the same formulas libebur128 uses.
func kFilters(rate int) (shelf, hp biquad) {
	fs := float64(rate)
	f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f0 / fs)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf = biquad{
		b0: (vh + vb*k/q + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q + k*k) / a0,
		a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0,
	}
	f0, q = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f0 / fs)
	a0 = 1 + k/q + k*k
	hp = biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	return
}

// weights are the BS.1770 channel gains: 1.0 front, 1.41 surround, LFE excluded.
func weights(ch int) []float64 {
	w := make([]float64, ch)
	for i := range w {
		w[i] = 1
	}
	switch {
	case ch == 4:
		w[2], w[3] = 1.41, 1.41
	case ch == 5:
		w[3], w[4] = 1.41, 1.41
	case ch >= 6:
		w[3], w[4], w[5] = 0, 1.41, 1.41
	}
	return w
}

// analyser consumes interleaved frames and emits one block per 100 ms.
type analyser struct {
	ch, hop, fill int
	w             []float64
	shelf, hp     []biquad
	acc           []float64 // sum of squares per channel in the current 100 ms
	ring          [4][]float64
	n             int // completed 100 ms sub-blocks
	m             Measure
}

func newAnalyser(ch, rate int) *analyser {
	a := &analyser{ch: ch, hop: rate / 10, w: weights(ch), acc: make([]float64, ch)}
	if a.hop < 1 {
		a.hop = 1
	}
	s, h := kFilters(rate)
	for i := 0; i < ch; i++ {
		a.shelf, a.hp = append(a.shelf, s), append(a.hp, h)
	}
	for i := range a.ring {
		a.ring[i] = make([]float64, ch)
	}
	return a
}

func (a *analyser) frame(get func(c int) float32) {
	for c := 0; c < a.ch; c++ {
		x := float64(get(c))
		if p := math.Abs(x); p > a.m.Peak {
			a.m.Peak = p
		}
		y := a.hp[c].step(a.shelf[c].step(x))
		a.acc[c] += y * y
	}
	if a.fill++; a.fill < a.hop {
		return
	}
	copy(a.ring[a.n%4], a.acc)
	for c := range a.acc {
		a.acc[c] = 0
	}
	a.fill = 0
	if a.n++; a.n >= 4 {
		sum := 0.0
		for c := 0; c < a.ch; c++ {
			ms := 0.0
			for _, r := range a.ring {
				ms += r[c]
			}
			sum += a.w[c] * ms / float64(4*a.hop)
		}
		if sum <= 0 {
			a.m.Blocks = append(a.m.Blocks, math.Inf(-1))
		} else {
			a.m.Blocks = append(a.m.Blocks, lufsOf(sum))
		}
	}
}

// FromPCM measures planar samples (one slice per channel).
func FromPCM(samples [][]float32, rate int) Measure {
	if len(samples) == 0 || rate <= 0 {
		return Measure{}
	}
	a := newAnalyser(len(samples), rate)
	for i := range samples[0] {
		a.frame(func(c int) float32 { return samples[c][i] })
	}
	return a.m
}

type wavFormat struct{ ch, rate int }

// readWAVHeader walks the RIFF chunks up to "data". ffmpeg writes a data size
// of 0 or 0xFFFFFFFF on a pipe, so the size is ignored and EOF ends the audio.
func readWAVHeader(r io.Reader) (wavFormat, error) {
	var h [12]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return wavFormat{}, fmt.Errorf("loudness: wav header: %w", err)
	}
	if string(h[0:4]) != "RIFF" || string(h[8:12]) != "WAVE" {
		return wavFormat{}, errors.New("loudness: not a wav stream")
	}
	var f wavFormat
	haveFmt := false
	for {
		var c [8]byte
		if _, err := io.ReadFull(r, c[:]); err != nil {
			return wavFormat{}, fmt.Errorf("loudness: wav chunk: %w", err)
		}
		size := int64(binary.LittleEndian.Uint32(c[4:]))
		switch string(c[0:4]) {
		case "data":
			if !haveFmt {
				return wavFormat{}, errors.New("loudness: wav data before fmt")
			}
			return f, nil
		case "fmt ":
			if size < 16 || size > 1024 {
				return wavFormat{}, errors.New("loudness: bad fmt chunk")
			}
			b := make([]byte, size+size%2)
			if _, err := io.ReadFull(r, b); err != nil {
				return wavFormat{}, err
			}
			tag := binary.LittleEndian.Uint16(b[0:])
			if tag == 0xFFFE && size >= 26 { // WAVE_FORMAT_EXTENSIBLE: real tag leads the sub-format GUID
				tag = binary.LittleEndian.Uint16(b[24:])
			}
			f.ch = int(binary.LittleEndian.Uint16(b[2:]))
			f.rate = int(binary.LittleEndian.Uint32(b[4:]))
			bits := binary.LittleEndian.Uint16(b[14:])
			if tag != 3 || bits != 32 || f.ch < 1 || f.ch > 32 || f.rate < 8000 {
				return wavFormat{}, fmt.Errorf("loudness: unsupported wav (tag %d, %d bit, %d ch, %d Hz)", tag, bits, f.ch, f.rate)
			}
			haveFmt = true
		default:
			if size > 1<<20 {
				return wavFormat{}, errors.New("loudness: oversized wav chunk")
			}
			if _, err := io.CopyN(io.Discard, r, size+size%2); err != nil {
				return wavFormat{}, err
			}
		}
	}
}

func measureWAV(r io.Reader) (Measure, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	f, err := readWAVHeader(br)
	if err != nil {
		return Measure{}, err
	}
	a := newAnalyser(f.ch, f.rate)
	frameBytes := 4 * f.ch
	buf := make([]byte, frameBytes*4096)
	for {
		n, err := io.ReadFull(br, buf)
		for i := 0; i+frameBytes <= n; i += frameBytes {
			p := buf[i:]
			a.frame(func(c int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(p[4*c:])) })
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return a.m, nil
			}
			return Measure{}, err
		}
	}
}

// Analyse decodes file with ffmpeg to float WAV on a pipe and measures it.
func Analyse(ctx context.Context, ffmpegPath, file string) (Measure, error) {
	ctx, cancel := context.WithTimeout(ctx, analyseLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-nostats", "-nostdin", "-v", "error",
		"-i", file, "-vn", "-map", "0:a:0", "-map_metadata", "-1", "-f", "wav", "-c:a", "pcm_f32le", "-")
	hide(cmd)
	var se strings.Builder
	cmd.Stderr = &limitedWriter{w: &se, left: 4096}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Measure{}, err
	}
	if err := cmd.Start(); err != nil {
		return Measure{}, err
	}
	m, merr := measureWAV(out)
	if merr != nil {
		cancel() // refused header: stop the decode instead of draining it
	}
	_, _ = io.Copy(io.Discard, out)
	werr := cmd.Wait()
	if merr != nil {
		return Measure{}, fmt.Errorf("%w (%s)", merr, strings.TrimSpace(se.String()))
	}
	if werr != nil {
		return Measure{}, fmt.Errorf("loudness: ffmpeg: %v (%s)", werr, strings.TrimSpace(se.String()))
	}
	return m, nil
}

type limitedWriter struct {
	w    io.Writer
	left int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	n := len(p)
	if n > l.left {
		p = p[:l.left]
	}
	l.left -= len(p)
	_, _ = l.w.Write(p)
	return n, nil
}
