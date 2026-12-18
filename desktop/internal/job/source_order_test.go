package job

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/format"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func TestAutoChainIsTheLadder(t *testing.T) {
	cfg := Config{Format: format.FLAC, Allow16: true, DisabledSources: []string{"amazon"}}
	steps, reasons := cfg.chain()
	if !reflect.DeepEqual(steps, format.Ladder(cfg.Format, cfg.ladderOptions())) || reasons != nil {
		t.Fatalf("auto chain %v %v", steps, reasons)
	}
}

// TIDAL only: Deezer could serve the track (and is first in the 16-bit ladder), but it was not chosen.
// (Amazon steps need FFmpeg, which these tests do not have; the live check covers Amazon.)
func TestCustomSingleSourceFailsWithoutFallback(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": "111", "tidal": "222", "asin": "B0X"}
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	cfg := cfg16
	cfg.SourceOrder = []string{"tidal"}
	r, err := DownloadTrack(ctx, c, p, track, cfg, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || p.placed != 0 {
		t.Fatalf("tidal-only fell back: %+v %v", r, err)
	}
	if !reflect.DeepEqual(ns.Reasons, []string{"tidal:lossless: not available"}) {
		t.Fatalf("reasons %v", ns.Reasons)
	}
	if fk.Hits["/go/v1/free/stream/deezer/111"] != 0 {
		t.Fatalf("an unchosen source was asked: %v", fk.Hits)
	}
}

func TestCustomSingleSourceDownloads(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": "111", "tidal": "222", "asin": "B0X"}
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	fk.Stream("tidal", "222", flac(5000), "audio/flac")
	cfg := cfg16
	cfg.SourceOrder = []string{"tidal"}
	if r, err := DownloadTrack(ctx, c, p, track, cfg, nil); err != nil || r.Source != "tidal" || fk.Hits["/go/v1/free/stream/deezer/111"] != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

// The user's order wins over the format's ladder, both ways round.
func TestCustomOrderTriedInOrder(t *testing.T) {
	for _, tc := range []struct {
		order []string
		want  string
	}{{[]string{"netease", "tidal", "deezer"}, "tidal"}, {[]string{"deezer", "tidal"}, "deezer"}} {
		c, fk, p := setup(t)
		fk.IDsBody = map[string]any{"deezer": "111", "tidal": "222", "asin": "B0X"}
		fk.Stream("deezer", "111", flac(5000), "audio/flac")
		fk.Stream("tidal", "222", flac(5000), "audio/flac")
		cfg := cfg16
		cfg.SourceOrder = tc.order
		r, err := DownloadTrack(ctx, c, p, track, cfg, nil)
		if err != nil || r.Source != tc.want {
			t.Fatalf("%v: %+v %v", tc.order, r, err)
		}
		if tc.want == "tidal" && (fk.Hits["/go/v1/free/stream/deezer/111"] != 0 || len(r.Reasons) != 1 || !strings.HasPrefix(r.Reasons[0], "netease: ")) {
			t.Fatalf("%v: not tried in order: %v %v", tc.order, r.Reasons, fk.Hits)
		}
	}
}

func TestCustomImpossibleFormatExplains(t *testing.T) {
	c, fk, p := setup(t)
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	cfg := cfg16
	cfg.SourceOrder = []string{"youtube", "jiosaavn"}
	_, err := DownloadTrack(ctx, c, p, track, cfg, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || !reflect.DeepEqual(ns.Reasons, []string{"youtube: format not offered", "jiosaavn: format not offered"}) {
		t.Fatalf("%v", err)
	}
	stub(t, func(context.Context, meta.Track, func(d, tot int64)) (Result, error) { return Result{}, err })
	var evs []RowEvent
	s := DownloadRelease(ctx, c, nil, []meta.Track{track}, cfg, func(e RowEvent) { evs = append(evs, e) })
	if len(s.Notes) == 0 || !strings.Contains(s.Notes[0], "None of the sources you chose") {
		t.Fatalf("summary notes %v", s.Notes)
	}
	last := evs[len(evs)-1]
	if last.State != "failed" || last.Kind != "no_source" || !reflect.DeepEqual(last.Tried, ns.Reasons) {
		t.Fatalf("row event %+v", last)
	}
}

// A chosen source that cannot give the format is explained next to the ones that were tried.
func TestCustomMixedFormatReasons(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": nil, "asin": nil}
	cfg := cfg16
	cfg.SourceOrder = []string{"youtube", "tidal"}
	_, err := DownloadTrack(ctx, c, p, track, cfg, nil)
	var ns *NoSourceError
	if !errors.As(err, &ns) || !reflect.DeepEqual(ns.Reasons, []string{"youtube: format not offered", "tidal:lossless: not available"}) {
		t.Fatalf("%v", err)
	}
}

// Qobuz alone: the id comes from /ids ("qobuz"), the stream from /stream/qobuz (16-bit here).
func TestCustomQobuzOnly(t *testing.T) {
	c, fk, p := setup(t)
	fk.IDsBody = map[string]any{"deezer": "111", "tidal": "222", "asin": nil, "qobuz": "77469835"}
	fk.Stream("deezer", "111", flac(5000), "audio/flac")
	fk.Stream("qobuz", "77469835", flac(5000), "audio/flac")
	cfg := cfg16
	cfg.SourceOrder = []string{"qobuz"}
	r, err := DownloadTrack(ctx, c, p, track, cfg, nil)
	if err != nil || r.Source != "qobuz" || fk.Hits["/go/v1/free/stream/deezer/111"] != 0 || fk.Hits["/go/v1/free/stream/qobuz/77469835"] == 0 {
		t.Fatalf("%+v %v %v", r, err, fk.Hits)
	}
}

// Auto FLAC 16-bit reaches Qobuz after Deezer, TIDAL and Amazon have nothing.
func TestAutoReachesQobuz(t *testing.T) {
	c, fk, p := setup(t)
	tr := track
	tr.DeezerID = ""
	fk.IDsBody = map[string]any{"deezer": nil, "tidal": nil, "asin": nil, "qobuz": "77469835"}
	fk.Stream("qobuz", "77469835", flac(5000), "audio/flac")
	r, err := DownloadTrack(ctx, c, p, tr, cfg16, nil)
	if err != nil || r.Source != "qobuz" {
		t.Fatalf("%+v %v", r, err)
	}
}
