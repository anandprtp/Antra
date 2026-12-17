package analyzer

// Spectral analysis: a fresh Go port of antra-wails/spectrum.go (FFT,
// averaged spectrum, cutoff and verdict) working on PCM the app already decoded.

import (
	"fmt"
	"math"
	"math/bits"
	"sort"
)

const (
	fftSize     = 4096
	maxFFT      = 4096 // FFT frames per file, spread evenly over the decoded audio
	MaxCols     = 2048 // spectrogram width cap (C7-R9)
	MaxRows     = 512  // spectrogram height cap
	specFloorDb = -100.0

	wallSearchLoHz = 8000.0  // no consumer encoder places a low-pass below this
	codecMaxWallHz = 21000.0 // ...nor passes content above this
	wallDropMinDb  = 20.0    // a codec wall is abrupt; programme material is not
	codecFloorDb   = -88.0   // a codec zeroes the bins above its wall
	contentFloorDb = -70.0   // "content reaches this far", relative to peak
	losslessTopHz  = 20500.0 // content past here is out of reach of lossy codecs
	upsampleMaxHz  = 24500.0 // a resampler's wall from a 44.1/48 kHz source sits below this
)

// Spectrogram is the quantised time x frequency picture the UI draws:
// Cols[t][f] maps specFloorDb..0 dB onto 0..255, row 0 is 0 Hz, the top row MaxHz.
type Spectrogram struct {
	Cols    [][]byte `json:"cols"` // JSON: one base64 string per column
	MaxHz   int      `json:"maxHz"`
	Seconds float64  `json:"seconds"`
}

type spectral struct {
	cutoffHz   int
	confidence float64
	verdict    string
	guess      string
	spec       Spectrogram
}

// fft is an in-place radix-2 FFT; len(re) is a power of two.
func fft(re, im []float64) {
	n := len(re)
	shift := 64 - uint(bits.Len(uint(n))-1)
	for i := 0; i < n; i++ { // bit-reversal permutation
		if j := int(bits.Reverse64(uint64(i)) >> shift); i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for length := 2; length <= n; length <<= 1 {
		ang := -2 * math.Pi / float64(length)
		wRe, wIm := math.Cos(ang), math.Sin(ang)
		half := length / 2
		for i := 0; i < n; i += length {
			cRe, cIm := 1.0, 0.0
			for j := 0; j < half; j++ {
				a, b := i+j, i+j+half
				vRe := re[b]*cRe - im[b]*cIm
				vIm := re[b]*cIm + im[b]*cRe
				re[a], im[a], re[b], im[b] = re[a]+vRe, im[a]+vIm, re[a]-vRe, im[a]-vIm
				cRe, cIm = cRe*wRe-cIm*wIm, cRe*wIm+cIm*wRe
			}
		}
	}
}

// analyseSpectrum averages the power spectrum over up to maxFFT frames of the
// mono mix, builds the spectrogram and derives the verdict.
func analyseSpectrum(mono []float32, rate int) (spectral, error) {
	if rate <= 0 || len(mono) < fftSize {
		return spectral{}, fmt.Errorf("not enough audio to analyse (%d samples)", len(mono))
	}
	frames := min((len(mono)-fftSize)/(fftSize/2)+1, maxFFT)
	step := 0.0
	if frames > 1 {
		step = float64(len(mono)-fftSize) / float64(frames-1)
	}
	cols := min(frames, MaxCols)
	bins := fftSize / 2
	rows := min(MaxRows, bins)
	win := make([]float64, fftSize)
	for i := range win {
		win[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(fftSize-1)))
	}
	acc := make([]float64, bins)
	pooled := make([][]float64, cols)
	for c := range pooled {
		pooled[c] = make([]float64, rows)
	}
	re, im := make([]float64, fftSize), make([]float64, fftSize)
	used := 0
	for f := 0; f < frames; f++ {
		off := int(float64(f) * step)
		energy := 0.0
		for i := 0; i < fftSize; i++ {
			s := float64(mono[off+i])
			energy += s * s
			re[i], im[i] = s*win[i], 0
		}
		fft(re, im)
		col := pooled[f*cols/frames]
		silent := math.Sqrt(energy/fftSize) < 1e-4 // silence would drag the average down
		for b := 0; b < bins; b++ {
			p := re[b]*re[b] + im[b]*im[b]
			if !silent {
				acc[b] += p
			}
			if r := b * rows / bins; p > col[r] {
				col[r] = p // max-pool: a narrow real component must stay visible
			}
		}
		if !silent {
			used++
		}
	}
	out := spectral{verdict: "unknown", spec: Spectrogram{Cols: quantise(pooled), MaxHz: rate / 2,
		Seconds: float64(len(mono)) / float64(rate)}}
	if used == 0 {
		return out, nil // digital silence: nothing to judge
	}
	peak := 0.0
	for b := range acc {
		peak = max(peak, acc[b])
	}
	db := make([]float64, bins)
	for b := range acc {
		db[b] = 10 * math.Log10(acc[b]/peak+1e-20)
	}
	deriveVerdict(&out, db, rate, used)
	return out, nil
}

// quantise maps pooled power onto bytes relative to the loudest cell.
func quantise(cols [][]float64) [][]byte {
	peak := 0.0
	for _, c := range cols {
		for _, v := range c {
			peak = max(peak, v)
		}
	}
	out := make([][]byte, len(cols))
	for i, c := range cols {
		row := make([]byte, len(c))
		if peak > 0 {
			for r, v := range c {
				d := 10 * math.Log10(v/peak+1e-20)
				row[r] = byte(math.Max(0, math.Min(1, (d-specFloorDb)/-specFloorDb)) * 255)
			}
		}
		out[i] = row
	}
	return out
}

// deriveVerdict finds where content ends and looks for a codec-shaped wall:
// abrupt, low enough for a codec, and landing in a digital floor. Thresholds
// are absolute frequencies, never fractions of Nyquist (hi-res masters have
// no content above ~24 kHz and are not lossy for it).
func deriveVerdict(out *spectral, db []float64, rate, frames int) {
	bins := len(db)
	binHz := float64(rate) / 2 / float64(bins)
	sm := movingAverage(db, max(1, int(200/binHz+0.5)))
	contentTop := 0.0
	for b := bins - 1; b >= 0; b-- {
		if sm[b] > contentFloorDb {
			contentTop = float64(b+1) * binHz
			break
		}
	}
	step := max(1, int(1000/binHz+0.5))
	wallBin, wallDrop, floorAbove := -1, 0.0, 0.0
	for b := int(wallSearchLoHz/binHz + 0.5); b+step < bins; b++ {
		d := sm[b] - sm[b+step]
		hi := min(b+3*step, bins)
		if d <= wallDrop || hi <= b+step {
			continue
		}
		wallBin, wallDrop = b, d
		floorAbove = percentile(sm[b+step:hi], 0.5)
	}
	wallHz := 0.0
	if wallBin > 0 {
		wallHz = float64(wallBin+1) * binHz
	}
	out.cutoffHz = int(contentTop)
	steep := wallDrop >= wallDropMinDb && wallHz > 0 && floorAbove <= codecFloorDb
	conf := 0.30
	switch {
	case steep && wallHz <= codecMaxWallHz:
		out.verdict, out.guess = "likely_lossy", guessEncoder(out.cutoffHz)
		conf = wallConf(wallDrop)
	case steep && rate >= 88200 && wallHz <= upsampleMaxHz:
		// A hi-res file whose content stops dead at a 44.1/48 kHz Nyquist: resampled up, not lossy.
		out.verdict, out.guess = "upsampled", "44.1/48 kHz source"
		conf = wallConf(wallDrop)
	case contentTop >= losslessTopHz:
		out.verdict, conf = "lossless", 0.75
		if contentTop >= 21500 {
			conf = 0.90
		}
	}
	if frames < 60 {
		conf *= 0.6
	}
	out.confidence = conf
}

func wallConf(drop float64) float64 {
	switch {
	case drop >= 35:
		return 0.95
	case drop >= 27:
		return 0.85
	}
	return 0.75
}

// encoderBands maps where content stops to the encoder settings that typically cut there.
var encoderBands = []struct {
	below int
	name  string
}{{11500, "≈64 kbps or lower"}, {15000, "MP3 ≈128 kbps"}, {16500, "MP3 ≈160 kbps / AAC ≈96 kbps"},
	{18000, "MP3 ≈192 kbps / AAC ≈128 kbps"}, {19500, "AAC ≈256 kbps"}, {20500, "MP3 ≈320 kbps"}}

func guessEncoder(cutoffHz int) string {
	for _, e := range encoderBands {
		if cutoffHz < e.below {
			return e.name
		}
	}
	return "high-bitrate lossy"
}

// movingAverage is a centred box filter of width n, clipped at the edges (prefix sums).
func movingAverage(x []float64, n int) []float64 {
	pre := make([]float64, len(x)+1)
	for i, v := range x {
		pre[i+1] = pre[i] + v
	}
	out := make([]float64, len(x))
	for i := range x {
		lo, hi := max(0, i-n/2), min(len(x), i+n/2+1)
		out[i] = (pre[hi] - pre[lo]) / float64(hi-lo)
	}
	return out
}

func percentile(x []float64, p float64) float64 {
	if len(x) == 0 {
		return 0
	}
	c := append([]float64(nil), x...)
	sort.Float64s(c)
	return c[min(len(c)-1, max(0, int(p*float64(len(c)-1))))]
}
