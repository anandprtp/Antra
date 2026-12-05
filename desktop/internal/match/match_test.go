package match

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/meta"
)

type vector struct {
	QueryTitle   string   `json:"query_title"`
	QueryArtists []string `json:"query_artists"`
	ResultTitle  string   `json:"result_title"`
	ResultArtist string   `json:"result_artist"`
	Expected     float64  `json:"expected"`
	Source       string   `json:"source"`
}

func TestVectors(t *testing.T) {
	b, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []vector
	if err := json.Unmarshal(b, &vs); err != nil {
		t.Fatal(err)
	}
	if len(vs) < 50 {
		t.Fatalf("only %d vectors", len(vs))
	}
	for _, v := range vs {
		var arts []string
		if v.ResultArtist != "" {
			arts = []string{v.ResultArtist}
		}
		got := Score(meta.Track{Title: v.QueryTitle, Artists: v.QueryArtists},
			Candidate{Title: v.ResultTitle, Artists: arts})
		if math.Abs(got-v.Expected) > 0.01 {
			t.Errorf("%q/%q vs %q/%q: got %.4f want %.4f (%s)", v.QueryTitle, v.QueryArtists, v.ResultTitle, v.ResultArtist, got, v.Expected, v.Source)
		}
		if (got >= 0.70) != (v.Expected >= 0.70) {
			t.Errorf("accept flipped for %q vs %q: got %.4f want %.4f", v.QueryTitle, v.ResultTitle, got, v.Expected)
		}
	}
}

func bp(b bool) *bool { return &b }

func cand(title, artist string, ms int, ex *bool) Candidate {
	return Candidate{Title: title, Artists: []string{artist}, DurationMs: ms, Explicit: ex}
}

func TestSevereDurationMismatch(t *testing.T) {
	cases := []struct {
		want, got int
		sev       bool
	}{
		{200000, 45000, true},  // clip
		{200000, 150000, true}, // <80% and 50 s off
		{200000, 190000, false},
		{200000, 270000, true},  // >130% and 70 s over
		{200000, 255000, false}, // under 130%
		{30000, 5000, true},     // 25 s off
		{30000, 15000, false},   // <80% but only 15 s off
		{0, 45000, false},       // unknown is never severe
		{200000, 0, false},
	}
	for _, c := range cases {
		if got := SevereDurationMismatch(c.want, c.got); got != c.sev {
			t.Errorf("(%d,%d) = %v want %v", c.want, c.got, got, c.sev)
		}
	}
}

func TestPick(t *testing.T) {
	tr := meta.Track{Title: "Blue Sky", Artists: []string{"Band"}, DurationMs: 200000, Explicit: bp(true)}
	if _, ok := Pick(tr, nil, Opts{}); ok {
		t.Fatal("empty list must not pick")
	}
	clip := cand("Blue Sky", "Band", 45000, nil)
	if _, ok := Pick(tr, []Candidate{clip}, Opts{}); ok {
		t.Fatal("45 s clip of 200 s song accepted")
	}
	clean, expl := cand("Blue Sky", "Band", 200000, bp(false)), cand("Blue Sky", "Band", 200000, bp(true))
	if i, ok := Pick(tr, []Candidate{clean, expl}, Opts{PreferExplicit: true}); !ok || i != 1 {
		t.Fatalf("explicit must win, got %d %v", i, ok)
	}
	if i, ok := Pick(tr, []Candidate{clean}, Opts{PreferExplicit: true}); !ok || i != 0 {
		t.Fatalf("clean alone must still be accepted, got %d %v", i, ok)
	}
	// without the preference, nearer duration wins the tie
	near := cand("Blue Sky", "Band", 199000, bp(false))
	far := cand("Blue Sky", "Band", 205000, bp(true))
	if i, _ := Pick(tr, []Candidate{far, near}, Opts{}); i != 1 {
		t.Fatalf("tie must go to the nearer duration, got %d", i)
	}
	// strict raises the bar: a 0.8x title-score hit passes 0.70 but not 0.85
	weak := cand("Blue Moon", "Band", 200000, nil)
	loose, strict := Opts{}, Opts{Strict: true}
	if Score(tr, weak) < 0.70 || Score(tr, weak) >= 0.85 {
		t.Fatalf("fixture score %.3f not between thresholds", Score(tr, weak))
	}
	if _, ok := Pick(tr, []Candidate{weak}, loose); !ok {
		t.Fatal("loose should accept")
	}
	if _, ok := Pick(tr, []Candidate{weak}, strict); ok {
		t.Fatal("strict should reject")
	}
}

func TestQueryTitleVersion(t *testing.T) {
	art := []string{"Band"}
	sc := func(title, version, cand string) float64 {
		return Score(meta.Track{Title: title, Version: version, Artists: art}, Candidate{Title: cand, Artists: art})
	}
	for _, v := range []string{"(Live)", "Live"} {
		if got := sc("Song (Live)", v, "Song (Live)"); got != 1 {
			t.Errorf("title already has version, Version %q: live candidate %.3f", v, got)
		}
	}
	if got := sc("Song", "Live", "Song (Live)"); got != 1 {
		t.Errorf("Song+Live vs live: %.3f", got)
	}
	if got := sc("Song", "Live", "Song"); got > 0.40 {
		t.Errorf("Song+Live vs studio: %.3f", got)
	}
	if got := sc("Alive", "Live", "Alive (Live)"); got < 0.95 {
		t.Errorf("Alive+Live vs live: %.3f", got)
	}
	if got := sc("Alive", "Live", "Alive"); got > 0.40 {
		t.Errorf("Alive+Live vs studio: %.3f", got)
	}
	if got := sc("Song", "", "Song"); got != 1 {
		t.Errorf("empty version: %.3f", got)
	}
}

func TestPickMore(t *testing.T) {
	tr := meta.Track{Title: "Blue Sky", Artists: []string{"Band"}, DurationMs: 200000, Explicit: bp(true)}
	clip := cand("Blue Sky", "Band", 45000, nil)
	ok := cand("Blue Sky", "Band", 200000, nil)
	if i, found := Pick(tr, []Candidate{clip, ok}, Opts{}); !found || i != 1 {
		t.Fatalf("severe mismatch must lose to the valid one, got %d %v", i, found)
	}
	// unknown explicitness is not clean: no penalty, so the nearer duration still wins the tie
	unk := cand("Blue Sky", "Band", 200000, nil)
	expl := cand("Blue Sky", "Band", 203000, bp(true))
	if i, _ := Pick(tr, []Candidate{expl, unk}, Opts{PreferExplicit: true}); i != 1 {
		t.Fatalf("nil Explicit must not be penalised, got %d", i)
	}
}
