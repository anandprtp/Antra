package verify

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func randPrint(r *rand.Rand, n int) []uint32 {
	p := make([]uint32, n)
	for i := range p {
		p[i] = r.Uint32()
	}
	return p
}

func TestBitErrorRate(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	full := randPrint(r, 500)

	if s, _, ok := BestBitErrorRate(full[:200], full[:200]); !ok || s != 0 {
		t.Errorf("identical: %v %v", s, ok)
	}
	// the preview is cut from full[100:300]; 12 items are trimmed from each end. The coarse
	// pass looks at every 4th offset from -(m-120), so keep the shift on that grid.
	s, off, ok := BestBitErrorRate(full, append([]uint32{}, full[100:300]...))
	if !ok || s != 0 || off != 112 {
		t.Errorf("shifted: score %v offset %d ok %v, want 0 at 112", s, off, ok)
	}
	s, _, _ = BestBitErrorRate(randPrint(r, 400), randPrint(r, 300))
	if s < 0.40 || s > 0.52 {
		t.Errorf("random prints scored %v, want about 0.5", s)
	}
	if s, _, ok := BestBitErrorRate(randPrint(r, 100), randPrint(r, 100)); s != 1 || ok {
		t.Errorf("short overlap: %v %v, want 1.0", s, ok)
	}
	// a noisy copy (some bit flips) still scores low
	noisy := append([]uint32{}, full[100:300]...)
	for i := range noisy {
		noisy[i] ^= 1 << (uint(i) % 32)
	}
	if s, _, _ := BestBitErrorRate(full, noisy); s > 0.05 {
		t.Errorf("noisy copy scored %v", s)
	}
}

func TestParseFingerprint(t *testing.T) {
	got, err := parseFingerprint([]byte(`{"duration":30,"fingerprint":[1,4294967295,-1]}`))
	if err != nil || len(got) != 3 || got[1] != 0xFFFFFFFF || got[2] != 0xFFFFFFFF {
		t.Errorf("%v %v", got, err)
	}
	if _, err := parseFingerprint([]byte(`{"fingerprint":[]}`)); err == nil {
		t.Error("empty must error")
	}
}

func TestVerifySkipsWithoutFpcalc(t *testing.T) {
	t.Setenv("ANTRA_FPCALC", "")
	t.Setenv("PATH", t.TempDir())
	v, err := Check(context.Background(), meta.Track{ISRC: "USUM71703861"}, "x.flac", 0.35, nil)
	if err != nil || v.Ran || v.Reason != "fpcalc not found" {
		t.Errorf("%+v %v", v, err)
	}
}

// fakeServers answers Deezer and iTunes lookups and serves a preview file.
func fakeServers(t *testing.T, deezerPreview bool, itunesDur float64) (calls *atomic.Int32) {
	calls = new(atomic.Int32)
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/dz/track/", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if deezerPreview {
			w.Write([]byte(`{"preview":"` + srv.URL + `/p.mp3"}`))
		} else {
			w.Write([]byte(`{"error":{"code":800}}`))
		}
	})
	mux.HandleFunc("/it/search", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"results":[
		 {"previewUrl":"` + srv.URL + `/p.m4a","trackName":"Wrong Song","artistName":"Someone","trackTimeMillis":200000},
		 {"previewUrl":"` + srv.URL + `/p.m4a","trackName":"Hello (Live)","artistName":"Adele","trackTimeMillis":` + ftoa(itunesDur) + `}]}`))
	})
	mux.HandleFunc("/p.mp3", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("preview")) })
	mux.HandleFunc("/p.m4a", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("preview")) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oldD, oldI := deezerBase, itunesBase
	deezerBase, itunesBase = srv.URL+"/dz", srv.URL+"/it"
	allowHTTP, allowLocal = true, true
	t.Cleanup(func() { deezerBase, itunesBase = oldD, oldI; allowHTTP, allowLocal = false, false })
	return calls
}

func ftoa(f float64) string { return fmt.Sprintf("%.0f", f) }

func setFingerprints(t *testing.T, preview, file []uint32) *[]string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "fpcalc")
	os.WriteFile(exe, []byte("x"), 0o755)
	t.Setenv("ANTRA_FPCALC", exe)
	old := fingerprint
	var seen []string
	fingerprint = func(_ context.Context, _ string, f string, length int) ([]uint32, error) {
		seen = append(seen, filepath.Ext(f))
		if length == 120 {
			return preview, nil
		}
		return file, nil
	}
	t.Cleanup(func() { fingerprint = old })
	return &seen
}

func tempCount(t *testing.T) int {
	m, _ := filepath.Glob(filepath.Join(os.TempDir(), "antra-preview-*"))
	return len(m)
}

func TestCheckDeezerMatchAndMismatch(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	full := randPrint(r, 400)
	before := tempCount(t)
	fakeServers(t, true, 0)
	seen := setFingerprints(t, append([]uint32{}, full[48:248]...), full)
	v, err := Check(context.Background(), meta.Track{ISRC: "GBAYE1500843", Title: "Hello"}, "x.flac", 0.35, nil)
	if err != nil || !v.Ran || !v.Match || v.Score != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	if len(*seen) != 2 || (*seen)[0] != ".mp3" {
		t.Errorf("fingerprinted %v", *seen)
	}
	if tempCount(t) != before {
		t.Error("preview temp file left behind")
	}
	// a different recording
	setFingerprints(t, randPrint(r, 200), full)
	v, _ = Check(context.Background(), meta.Track{ISRC: "GBAYE1500843"}, "x.flac", 0.35, nil)
	if !v.Ran || v.Match || !strings.Contains(v.Reason, "does not match") {
		t.Errorf("%+v", v)
	}
	// threshold is clamped: 0.9 acts as 0.45, and a score of 0.46 still fails
	if v, _ = Check(context.Background(), meta.Track{ISRC: "GBAYE1500843"}, "x.flac", 0.9, nil); v.Match && v.Score > 0.45 {
		t.Errorf("threshold not clamped: %+v", v)
	}
}

func TestCheckITunesFallbackGatesOnDuration(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	full := randPrint(r, 400)
	tr := meta.Track{ISRC: "GBAYE1500843", Title: "Hello", Artist: "Adele", DurationMs: 295000}

	fakeServers(t, false, 295500) // within 3 s
	seen := setFingerprints(t, append([]uint32{}, full[48:248]...), full)
	if v, _ := Check(context.Background(), tr, "x.flac", 0.35, nil); !v.Ran || !v.Match {
		t.Errorf("itunes hit: %+v", v)
	}
	if len(*seen) == 0 || (*seen)[0] != ".m4a" {
		t.Errorf("fingerprinted %v", *seen)
	}

	fakeServers(t, false, 250000) // a different cut: not used as the reference
	setFingerprints(t, nil, full)
	v, _ := Check(context.Background(), tr, "x.flac", 0.35, nil)
	if v.Ran || !strings.Contains(v.Reason, "no store preview") {
		t.Errorf("wrong-length hit was used: %+v", v)
	}
}

func TestCheckNeverFailsOnFingerprintTrouble(t *testing.T) {
	fakeServers(t, true, 0)
	setFingerprints(t, nil, nil)
	fingerprint = func(context.Context, string, string, int) ([]uint32, error) { return nil, os.ErrNotExist }
	v, err := Check(context.Background(), meta.Track{ISRC: "GBAYE1500843"}, "x.flac", 0.35, nil)
	if err != nil || v.Ran || v.Reason == "" {
		t.Errorf("%+v %v", v, err)
	}
}

func TestPreviewRefusesUnsafeURLs(t *testing.T) {
	ctx := context.Background()
	hc := &http.Client{}
	for _, u := range []string{
		"http://example.com/p.mp3",
		"http://127.0.0.1.attacker.example/p.mp3",
		"http://127.0.0.1:9/p.mp3",
		"https://127.0.0.1/p.mp3",
		"https://192.168.1.5/p.mp3",
	} {
		if p, err := downloadPreview(ctx, hc, u, ".mp3"); err == nil {
			os.Remove(p)
			t.Errorf("%s was accepted", u)
		}
	}
}

func TestPreviewRefusesRedirectToHTTP(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer plain.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/x", http.StatusFound)
	}))
	defer tls.Close()
	allowLocal = true // both servers are on 127.0.0.1; only the scheme rule is under test
	defer func() { allowLocal = false }()
	p, err := downloadPreview(context.Background(), tls.Client(), tls.URL+"/p.mp3", ".mp3")
	if err == nil {
		os.Remove(p)
		t.Fatal("an https to http redirect was followed")
	}
	if !strings.Contains(err.Error(), "not https") {
		t.Errorf("refused for the wrong reason: %v", err)
	}
}
