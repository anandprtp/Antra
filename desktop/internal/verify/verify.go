// Package verify checks that a downloaded file holds the recording that was
// asked for, by comparing its Chromaprint fingerprint with the store's free
// 30 s preview. It only ever reports a mismatch on positive evidence.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/anandprtp/Antra/desktop/internal/bundled"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

const (
	DefaultThreshold = 0.35
	minThreshold     = 0.20
	maxThreshold     = 0.45

	edgeItems     = 12  // previews fade in and out
	minOverlap    = 120 // about 15 s of audio
	coarseStride  = 4
	refineSpan    = 4
	previewMax    = 4 << 20
	jsonMax       = 8 << 20
	lookupTimeout = 15 * time.Second
	fpcalcTimeout = 120 * time.Second
)

// Verdict is the result of one check. Ran is false when nothing was compared;
// Reason then says why, and the track is left alone.
type Verdict struct {
	Ran    bool
	Score  float64
	Match  bool
	Reason string
}

// Overridable in tests.
var (
	deezerBase  = "https://api.deezer.com"
	itunesBase  = "https://itunes.apple.com"
	fingerprint = fpcalcFingerprint
	allowHTTP   = false // tests only: lets httptest's plain http servers through
	allowLocal  = false // tests only: lets httptest's 127.0.0.1 servers through
)

// previewURLOK is https only, and never a literal loopback/private address.
func previewURLOK(u *url.URL) error {
	if u.Scheme != "https" && !allowHTTP {
		return errors.New("preview url is not https")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && !allowLocal &&
		(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
		return errors.New("preview url points at a local address")
	}
	return nil
}

// FindFpcalc returns ANTRA_FPCALC, then fpcalc next to the app, then the one inside Antra.exe, then PATH.
func FindFpcalc() (string, error) {
	if p := os.Getenv("ANTRA_FPCALC"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	name := "fpcalc"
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
	return exec.LookPath("fpcalc")
}

// BestBitErrorRate slides preview across full and returns the lowest bit-error
// rate (0 = identical audio, about 0.5 = unrelated) and the offset into full
// where it was found. ok is false when there is too little overlap to judge.
func BestBitErrorRate(full, preview []uint32) (rate float64, offset int, ok bool) {
	if len(preview) > 3*edgeItems {
		preview = preview[edgeItems : len(preview)-edgeItems]
	}
	n, m := len(full), len(preview)
	if n < minOverlap || m < minOverlap {
		return 1, 0, false
	}
	score := func(off, stride int) float64 {
		a0, b0 := max(off, 0), max(-off, 0)
		overlap := min(n-a0, m-b0)
		if overlap < minOverlap {
			return 1
		}
		var errs, count int
		for k := 0; k < overlap; k += stride {
			errs += bits.OnesCount32(full[a0+k] ^ preview[b0+k])
			count++
		}
		return float64(errs) / (32 * float64(count))
	}
	type cand struct {
		rate float64
		off  int
	}
	var coarse []cand
	for off := -(m - minOverlap); off <= n-minOverlap; off += coarseStride {
		coarse = append(coarse, cand{score(off, coarseStride), off})
	}
	sort.Slice(coarse, func(i, j int) bool {
		if coarse[i].rate != coarse[j].rate {
			return coarse[i].rate < coarse[j].rate
		}
		return coarse[i].off < coarse[j].off
	})
	if len(coarse) > 3 {
		coarse = coarse[:3]
	}
	best, bestOff, found := 1.0, 0, false
	for _, c := range coarse {
		for o := c.off - refineSpan; o <= c.off+refineSpan; o++ {
			if s := score(o, 1); s < best {
				best, bestOff, found = s, o, true
			}
		}
	}
	return best, bestOff, found
}

func parseFingerprint(b []byte) ([]uint32, error) {
	var r struct {
		Fingerprint []int64 `json:"fingerprint"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if len(r.Fingerprint) == 0 {
		return nil, errors.New("empty fingerprint")
	}
	out := make([]uint32, len(r.Fingerprint))
	for i, v := range r.Fingerprint {
		out[i] = uint32(v) // older fpcalc prints the raw words signed
	}
	return out, nil
}

func fpcalcFingerprint(ctx context.Context, exe, file string, length int) ([]uint32, error) {
	ctx, cancel := context.WithTimeout(ctx, fpcalcTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-raw", "-json", "-length", strconv.Itoa(length), file)
	hide(cmd)
	var out bytes.Buffer
	cmd.Stdout = &capWriter{w: &out, left: jsonMax}
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return parseFingerprint(out.Bytes())
}

// capWriter keeps at most left bytes and drops the rest, so a runaway tool
// cannot fill memory.
type capWriter struct {
	w    io.Writer
	left int
}

func (c *capWriter) Write(p []byte) (int, error) {
	n := len(p)
	if n > c.left {
		p = p[:c.left]
	}
	c.left -= len(p)
	_, _ = c.w.Write(p)
	return n, nil
}

func getJSON(ctx context.Context, hc *http.Client, u string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, jsonMax)).Decode(v)
}

// downloadPreview saves at most 4 MiB of a preview to a temp file (a cut-off
// preview still fingerprints). The caller removes the file.
func downloadPreview(ctx context.Context, hc *http.Client, u, suffix string) (string, error) {
	pu, err := url.Parse(u)
	if err != nil {
		return "", err
	}
	if err := previewURLOK(pu); err != nil {
		return "", err
	}
	c := *hc // every redirect hop is held to the same rule
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return previewURLOK(r.URL)
	}
	hc = &c
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "antra-preview-*"+suffix)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, previewMax))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func deezerPreview(ctx context.Context, hc *http.Client, isrc string) (string, string) {
	if isrc == "" {
		return "", ""
	}
	var d struct {
		Preview string `json:"preview"`
	}
	if getJSON(ctx, hc, deezerBase+"/track/isrc:"+url.PathEscape(isrc), &d) != nil || d.Preview == "" {
		return "", ""
	}
	if p, err := downloadPreview(ctx, hc, d.Preview, ".mp3"); err == nil {
		return p, "deezer/isrc"
	}
	return "", ""
}

// itunesPreview accepts a hit only when title, artist and duration agree, so a
// cover, live cut or edit is never used as the reference.
func itunesPreview(ctx context.Context, hc *http.Client, t meta.Track) (string, string) {
	if t.Title == "" {
		return "", ""
	}
	artist := t.Artist
	if artist == "" && len(t.Artists) > 0 {
		artist = t.Artists[0]
	}
	q := url.Values{"term": {strings.TrimSpace(t.Title + " " + artist)}, "entity": {"song"}, "limit": {"25"}}
	var r struct {
		Results []struct {
			PreviewURL  string  `json:"previewUrl"`
			TrackName   string  `json:"trackName"`
			ArtistName  string  `json:"artistName"`
			TrackTimeMs float64 `json:"trackTimeMillis"`
		} `json:"results"`
	}
	if getJSON(ctx, hc, itunesBase+"/search?"+q.Encode(), &r) != nil {
		return "", ""
	}
	wantT, wantA := norm(t.Title), norm(artist)
	for _, it := range r.Results {
		if it.PreviewURL == "" {
			continue
		}
		gotT := norm(it.TrackName)
		if !strings.Contains(gotT, wantT) && !strings.Contains(wantT, gotT) {
			continue
		}
		if wantA != "" && !strings.Contains(norm(it.ArtistName), strings.Fields(wantA)[0]) {
			continue
		}
		if t.DurationMs > 0 {
			if it.TrackTimeMs == 0 || math.Abs(it.TrackTimeMs-float64(t.DurationMs)) > 3000 {
				continue
			}
		}
		if p, err := downloadPreview(ctx, hc, it.PreviewURL, ".m4a"); err == nil {
			return p, "itunes/search"
		}
	}
	return "", ""
}

// Check compares file with the store preview of t. It never fails the track:
// anything it cannot do comes back as Ran=false with a reason.
func Check(ctx context.Context, t meta.Track, file string, threshold float64, hc *http.Client) (Verdict, error) {
	exe, err := FindFpcalc()
	if err != nil {
		return Verdict{Reason: "fpcalc not found"}, nil
	}
	if !(threshold > 0) {
		threshold = DefaultThreshold
	}
	threshold = math.Min(math.Max(threshold, minThreshold), maxThreshold)
	if hc == nil {
		hc = &http.Client{Timeout: 2 * lookupTimeout}
	}
	preview, src := deezerPreview(ctx, hc, t.ISRC)
	if preview == "" {
		preview, src = itunesPreview(ctx, hc, t)
	}
	if preview == "" {
		return Verdict{Reason: "no store preview available for this track"}, nil
	}
	defer os.Remove(preview)
	pfp, err := fingerprint(ctx, exe, preview, 120)
	if err != nil {
		return Verdict{Reason: "preview could not be fingerprinted"}, nil
	}
	ffp, err := fingerprint(ctx, exe, file, 0)
	if err != nil {
		return Verdict{Reason: "download could not be fingerprinted"}, nil
	}
	score, _, ok := BestBitErrorRate(ffp, pfp)
	if !ok {
		return Verdict{Reason: "too little audio to compare"}, nil
	}
	v := Verdict{Ran: true, Score: score, Match: score <= threshold}
	if !v.Match {
		v.Reason = fmt.Sprintf("audio does not match the requested recording (difference %.2f, limit %.2f, preview from %s)", score, threshold, src)
	}
	return v, nil
}
