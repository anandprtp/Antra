package job

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/devicekey"
	"github.com/anandprtp/Antra/desktop/internal/freelane"
	"github.com/anandprtp/Antra/desktop/internal/freelane/freelanetest"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

var ctx = context.Background()

type placer struct {
	dir     string
	exists  bool
	placed  int
	partErr error
}

func (p *placer) PartPath(meta.Track) (string, error) {
	return filepath.Join(p.dir, "t.part"), p.partErr
}
func (p *placer) Exists(meta.Track) (string, bool) { return filepath.Join(p.dir, "t.flac"), p.exists }
func (p *placer) Place(_ context.Context, _ meta.Track, part string) (string, error) {
	p.placed++
	final := filepath.Join(p.dir, "t.flac")
	return final, os.Rename(part, final)
}

func setup(t *testing.T) (*freelane.Client, *freelanetest.Server, *placer) {
	t.Helper()
	fk := freelanetest.New(t)
	dir := t.TempDir()
	k, _, err := devicekey.LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := freelane.New(fk.URL, k, freelane.NewStore(dir))
	if err := c.Activate(ctx, freelanetest.GoodAT, "pc"); err != nil {
		t.Fatal(err)
	}
	return c, fk, &placer{dir: t.TempDir()}
}

func flac(n int) []byte {
	b := bytes.Repeat([]byte("x"), n)
	copy(b, "fLaC")
	return b
}

var track = meta.Track{Title: "T", Artist: "A", ISRC: "USUM72401994", DeezerID: "111", DurationMs: 200000}

func TestDeezerFirst(t *testing.T) {
	c, fk, p := setup(t)
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, p, track, nil)
	if err != nil || r.Source != "deezer" || p.placed != 1 || fk.Hits["/go/v1/free/ids"] != 0 {
		t.Fatalf("%+v %v placed=%d ids=%d", r, err, p.placed, fk.Hits["/go/v1/free/ids"])
	}
}

func TestDeezerNotAvailableUsesTidal(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": "222", "asin": nil}
	fk.Stream("tidal", "222", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, p, track, nil) // deezer 111 has no stream -> 404
	if err != nil || r.Source != "tidal" || len(r.Reasons) != 1 || r.Reasons[0] != "deezer: not available" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNoDeezerIDUsesIDsAndSkipsDeezerStream(t *testing.T) {
	c, fk, p := setup(t)
	tr := track
	tr.DeezerID = ""
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": "222", "asin": nil}
	fk.Stream("tidal", "222", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, p, tr, nil)
	if err != nil || r.Source != "tidal" || fk.Hits["/go/v1/free/stream/deezer/111"] != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestNoISRCNoTidal(t *testing.T) {
	c, fk, p := setup(t)
	tr := track
	tr.ISRC = ""
	_, err := DownloadTrack(ctx, c, p, tr, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || ns.Reasons[1] != "tidal: no ISRC" || fk.Hits["/go/v1/free/ids"] != 0 {
		t.Fatalf("%v", err)
	}
}

func TestNeedsConversionReasons(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": "222", "asin": nil}
	fk.Stream("tidal", "222", []byte("\x00\x00\x00 ftypmp4 not flac data"), "audio/mp4")
	_, err := DownloadTrack(ctx, c, p, track, nil)
	var ns *NoSourceError
	if !errors.Is(err, ErrNoSource) || !errors.As(err, &ns) ||
		ns.Reasons[0] != "deezer: not available" || ns.Reasons[1] != "tidal: needs conversion (coming soon)" || p.placed != 0 {
		t.Fatalf("%v", err)
	}
	if _, e := os.Stat(filepath.Join(p.dir, "t.part")); !os.IsNotExist(e) {
		t.Fatal("part left")
	}
}

func TestDailyLimitStopsAtOnce(t *testing.T) {
	c, fk, p := setup(t)
	fk.PerDay = 0
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	_, err := DownloadTrack(ctx, c, p, track, nil)
	var dl *ErrDailyLimit
	if !errors.As(err, &dl) || !dl.Reset.After(time.Now()) || dl.Reset.Hour() != 0 ||
		p.placed != 0 || fk.Hits["/go/v1/free/ids"] != 0 || fk.Hits["/go/v1/free/stream/tidal/222"] != 0 {
		t.Fatalf("%v", err)
	}
	if _, e := os.Stat(filepath.Join(p.dir, "t.part")); !os.IsNotExist(e) {
		t.Fatal("part left")
	}
}

func TestRateLimitedWaitsOnceAndRetries(t *testing.T) {
	c, fk, p := setup(t)
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	fk.Force["/go/v1/free/stream/deezer/111"] = &freelanetest.Forced{Status: 429, Kind: "rate_limited", RetryAfter: 90, Times: 1}
	var waited []time.Duration
	old := pause
	pause = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	defer func() { pause = old }()
	r, err := DownloadTrack(ctx, c, p, track, nil)
	if err != nil || r.Source != "deezer" || len(waited) != 1 || waited[0] != 30*time.Second {
		t.Fatalf("%+v %v %v", r, err, waited)
	}
}

func TestExistsCostsNothing(t *testing.T) {
	c, fk, p := setup(t)
	p.exists = true
	r, err := DownloadTrack(ctx, c, p, track, nil)
	if err != nil || !r.Skipped || r.Path == "" || len(fk.Hits) != 1 { // only activate
		t.Fatalf("%+v %v %v", r, err, fk.Hits)
	}
}

func TestCancelKeepsPart(t *testing.T) {
	c, fk, p := setup(t)
	fk.Stream("deezer", "111", flac(2<<20), "audio/flac")
	cctx, cancel := context.WithCancel(ctx)
	_, err := DownloadTrack(cctx, c, p, track, func(done, total int64) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	if fi, e := os.Stat(filepath.Join(p.dir, "t.part")); e != nil || fi.Size() == 0 {
		t.Fatalf("part not kept: %v", e)
	}
}

func TestSignedOut(t *testing.T) {
	c, fk, p := setup(t)
	fk.RevokeAll()
	_, err := DownloadTrack(ctx, c, p, track, nil)
	if !errors.Is(err, ErrSignedOut) {
		t.Fatalf("%v", err)
	}
}
