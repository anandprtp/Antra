package analyzer

import (
	"math"
	"sort"
)

// lraOf is EBU Tech 3342 loudness range: short-term loudness over exact 3 s
// windows of 100 ms sub-blocks (10 Hz), absolute gate -70 LUFS, relative gate
// -20 LU, then the 95th minus the 10th percentile. It K-weights the signal
// itself because internal/loudness keeps only 400 ms blocks, from which exact
// 3 s windows cannot be rebuilt.
func lraOf(ch [][]float32, rate int) float64 { return lra(shortTerm(ch, rate)) }

func lra(st []float64) float64 {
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
	rel := -0.691 + 10*math.Log10(sum/float64(len(abs))) - 20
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

// shortTerm returns the 3 s short-term loudness every 100 ms.
func shortTerm(ch [][]float32, rate int) []float64 {
	if len(ch) == 0 || rate < 10 {
		return nil
	}
	hop := rate / 10
	n := len(ch[0]) / hop // whole 100 ms sub-blocks
	sub := make([]float64, n)
	w := chanWeights(len(ch))
	for c, x := range ch {
		if w[c] == 0 {
			continue
		}
		shelf, hp := kWeighting(rate)
		for i := 0; i < n*hop; i++ {
			y := hp.step(shelf.step(float64(x[i])))
			sub[i/hop] += w[c] * y * y
		}
	}
	const win = 30 // 3 s
	if n < win {
		return nil
	}
	out := make([]float64, 0, n-win+1)
	s := 0.0
	for i, v := range sub {
		s += v
		if i >= win {
			s -= sub[i-win]
		}
		if i >= win-1 {
			if e := s / float64(win*hop); e > 0 {
				out = append(out, -0.691+10*math.Log10(e))
			} else {
				out = append(out, math.Inf(-1))
			}
		}
	}
	return out
}

type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (q *biquad) step(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// kWeighting is the ITU-R BS.1770 pre-filter (high shelf) and RLB high-pass at any rate.
func kWeighting(rate int) (shelf, hp biquad) {
	fs := float64(rate)
	k := math.Tan(math.Pi * 1681.974450955533 / fs)
	q := 0.7071752369554196
	vh := math.Pow(10, 3.999843853973347/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf = biquad{b0: (vh + vb*k/q + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q + k*k) / a0,
		a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	k, q = math.Tan(math.Pi*38.13547087602444/fs), 0.5003270373238773
	a0 = 1 + k/q + k*k
	hp = biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	return
}

// chanWeights: 1.0 front, 1.41 surround, LFE (4th of 6+) excluded, as BS.1770.
func chanWeights(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 1
	}
	switch {
	case n == 4:
		w[2], w[3] = 1.41, 1.41
	case n == 5:
		w[3], w[4] = 1.41, 1.41
	case n >= 6:
		w[3], w[4], w[5] = 0, 1.41, 1.41
	}
	return w
}
