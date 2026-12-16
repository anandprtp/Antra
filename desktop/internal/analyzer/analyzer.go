// Package analyzer measures an audio file in Go from PCM FFmpeg decodes
// (C7-R8: FFmpeg-Audio has no ffprobe and no analysis filters).
package analyzer

import (
	"context"
	"errors"
	"math"
	"os"
	"sort"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/ffmpeg"
	"github.com/anandprtp/Antra/desktop/internal/loudness"
)

const (
	MaxDecode    = 10 * time.Minute // a long mix is judged on its first 10 minutes (C7-R8)
	MaxPCMBytes  = 512 << 20
	SilenceDB    = -144.0 // reported for "no measurable level": JSON has no -Inf
	tpThreshold  = 0.5    // only oversample around samples within 6 dB of the peak
	tpPhases     = 4
	tpTapsPerPh  = 12
	lraWindow    = 27 // momentary blocks per short-term window (see shortTerm)
	lraRelGateLU = -20.0
)

// Report is everything the analyzer shows for one file.
type Report struct {
	Codec            string      `json:"codec"`
	Kbps             int         `json:"kbps"`
	SampleRate       int         `json:"sampleRate"`
	Bits             int         `json:"bits"`
	Channels         int         `json:"channels"`
	DurationS        float64     `json:"durationS"`
	PeakDB           float64     `json:"peakDb"`
	RMSDB            float64     `json:"rmsDb"`
	TruePeakDB       float64     `json:"truePeakDb"`
	LUFSI            float64     `json:"lufsI"`
	LRA              float64     `json:"lra"`
	CutoffHz         int         `json:"cutoffHz"`
	CutoffConfidence float64     `json:"cutoffConfidence"`
	Verdict          string      `json:"verdict"` // lossless|likely_lossy|upsampled|unknown
	EncoderGuess     string      `json:"encoderGuess"`
	Truncated        bool        `json:"truncated"`
	Spec             Spectrogram `json:"spec"`
}

// Analyze probes and decodes path and measures it. A file that is not audio,
// is empty, or decodes to too little audio is a plain error.
func Analyze(ctx context.Context, ff, path string) (Report, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Report{}, err
	}
	if st.Size() == 0 {
		return Report{}, errors.New("the file is empty")
	}
	info, err := ffmpeg.Probe(ctx, ff, path)
	if err != nil {
		return Report{}, err
	}
	pcm, err := loudness.DecodeWAV(ctx, ff, path, MaxDecode, MaxPCMBytes)
	if err != nil {
		return Report{}, err
	}
	r, err := fromPCM(pcm)
	if err != nil {
		return Report{}, err
	}
	r.Codec, r.Kbps, r.Bits = info.Codec, info.Kbps, info.Bits
	if info.SampleRate > 0 {
		r.SampleRate = info.SampleRate
	}
	if pcm.Truncated && info.Kbps > 0 {
		r.DurationS = float64(st.Size()) * 8 / float64(info.Kbps*1000) // estimate: only the start was decoded
	}
	return r, nil
}

// fromPCM computes levels, loudness, cutoff, verdict and the spectrogram.
func fromPCM(p loudness.PCM) (Report, error) {
	if len(p.Ch) == 0 || len(p.Ch[0]) < fftSize || p.Rate <= 0 {
		return Report{}, errors.New("not enough audio decoded to analyse")
	}
	n := len(p.Ch[0])
	r := Report{SampleRate: p.Rate, Channels: len(p.Ch), DurationS: float64(n) / float64(p.Rate), Truncated: p.Truncated}
	peak, sq, tp := 0.0, 0.0, 0.0
	mono := make([]float32, n)
	for _, ch := range p.Ch {
		cp := 0.0
		for i, x := range ch {
			v := float64(x)
			cp = math.Max(cp, math.Abs(v))
			sq += v * v
			mono[i] += x / float32(len(p.Ch))
		}
		peak = math.Max(peak, cp)
		tp = math.Max(tp, truePeak(ch, cp))
	}
	r.PeakDB, r.TruePeakDB = dbOf(peak), dbOf(tp)
	r.RMSDB = dbOf(math.Sqrt(sq / float64(n*len(p.Ch))))
	m := loudness.FromPCM(p.Ch, p.Rate)
	r.LUFSI = SilenceDB
	if l, ok := loudness.Integrated(m); ok {
		r.LUFSI = l
	}
	r.LRA = lra(m.Blocks)
	s, err := analyseSpectrum(mono, p.Rate)
	if err != nil {
		return Report{}, err
	}
	r.CutoffHz, r.CutoffConfidence, r.Verdict, r.EncoderGuess, r.Spec = s.cutoffHz, s.confidence, s.verdict, s.guess, s.spec
	return r, nil
}

func dbOf(x float64) float64 {
	if x <= 0 {
		return SilenceDB
	}
	return math.Max(SilenceDB, 20*math.Log10(x))
}

// tpFilter is the 4x interpolation low-pass (windowed sinc, 48 taps), split into phases.
var tpFilter = func() [tpPhases][tpTapsPerPh]float64 {
	var f [tpPhases][tpTapsPerPh]float64
	const L = tpPhases * tpTapsPerPh
	for i := 0; i < L; i++ {
		t := (float64(i) - float64(L-1)/2) / tpPhases
		s := 1.0
		if t != 0 {
			s = math.Sin(math.Pi*t) / (math.Pi * t)
		}
		w := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(L-1)))
		f[i%tpPhases][i/tpPhases] = s * w
	}
	return f
}()

// truePeak is the peak of x oversampled 4x (linear-phase FIR, BS.1770 style).
// shortcut: only windows around samples within 6 dB of the sample peak are
// interpolated (inter-sample overs stay within that in practice); upgrade to
// the full signal if a real file shows a miss.
func truePeak(x []float32, samplePeak float64) float64 {
	tp := samplePeak
	thr := samplePeak * tpThreshold
	last := -1
	for i, v := range x {
		if math.Abs(float64(v)) < thr {
			continue
		}
		for m := max(i, last+1); m < i+tpTapsPerPh; m++ {
			for k := 0; k < tpPhases; k++ {
				y := 0.0
				for j := 0; j < tpTapsPerPh; j++ {
					if idx := m - j; idx >= 0 && idx < len(x) {
						y += tpFilter[k][j] * float64(x[idx])
					}
				}
				tp = math.Max(tp, math.Abs(y))
			}
			last = m
		}
	}
	return tp
}

// lra is EBU Tech 3342 loudness range from 3 s short-term values (10 Hz):
// absolute gate -70 LUFS, relative gate -20 LU, then the 95th minus the 10th percentile.
func lra(blocks []float64) float64 {
	st := shortTerm(blocks)
	var abs []float64
	sum := 0.0
	for _, l := range st {
		if l > -70 {
			abs = append(abs, l)
			sum += math.Pow(10, (l+0.691)/10)
		}
	}
	if len(abs) < 2 {
		return 0
	}
	rel := -0.691 + 10*math.Log10(sum/float64(len(abs))) + lraRelGateLU
	var g []float64
	for _, l := range abs {
		if l > rel {
			g = append(g, l)
		}
	}
	if len(g) < 2 {
		return 0
	}
	sort.Float64s(g)
	at := func(p float64) float64 { return g[int(math.Round(p*float64(len(g)-1)))] }
	return at(0.95) - at(0.10)
}

// shortTerm turns momentary blocks (400 ms, 100 ms hop) into 3 s short-term
// loudness. shortcut: averaging 27 consecutive momentary energies spans the
// same 3 s of 100 ms sub-blocks but tapers the first and last 300 ms; exact
// windows need the sub-block energies, which loudness does not export.
func shortTerm(blocks []float64) []float64 {
	if len(blocks) < lraWindow {
		return nil
	}
	e := make([]float64, len(blocks))
	for i, b := range blocks {
		if !math.IsInf(b, 0) && !math.IsNaN(b) {
			e[i] = math.Pow(10, (b+0.691)/10)
		}
	}
	out := make([]float64, 0, len(e)-lraWindow+1)
	sum := 0.0
	for i, v := range e {
		sum += v
		if i >= lraWindow {
			sum -= e[i-lraWindow]
		}
		if i >= lraWindow-1 {
			if mean := sum / lraWindow; mean > 0 {
				out = append(out, -0.691+10*math.Log10(mean))
			} else {
				out = append(out, math.Inf(-1))
			}
		}
	}
	return out
}
