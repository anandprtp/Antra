package format

import (
	"reflect"
	"testing"
)

func labels(steps []Step) []string {
	out := []string{}
	for _, s := range steps {
		out = append(out, s.Service+":"+s.Quality)
	}
	return out
}

func TestCustomSingleSource(t *testing.T) {
	steps, missing := Custom(FLAC, Options{Allow16: true}, []string{"amazon"})
	if got, want := labels(steps), []string{"amazon:hires", "amazon:lossless"}; !reflect.DeepEqual(got, want) || missing != nil {
		t.Fatalf("got %v missing %v, want %v", got, missing, want)
	}
}

func TestCustomOrderIsTheUsersOrder(t *testing.T) {
	steps, _ := Custom(FLAC, Options{Allow16: true}, []string{"amazon", "tidal", "deezer"})
	want := []string{"amazon:hires", "amazon:lossless", "tidal:hires", "tidal:lossless", "deezer:lossless"}
	if got := labels(steps); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	steps, _ = Custom(FLAC, Options{Allow16: true}, []string{"deezer", "tidal", "amazon"})
	want = []string{"deezer:lossless", "tidal:hires", "tidal:lossless", "amazon:hires", "amazon:lossless"}
	if got := labels(steps); !reflect.DeepEqual(got, want) {
		t.Fatalf("reversed: got %v want %v", got, want)
	}
}

func TestCustomImpossibleFormat(t *testing.T) {
	steps, missing := Custom(FLAC, Options{Allow16: true}, []string{"youtube", "jiosaavn"})
	if len(steps) != 0 || !reflect.DeepEqual(missing, []string{"youtube", "jiosaavn"}) {
		t.Fatalf("steps %v missing %v", labels(steps), missing)
	}
	// 24-bit only: Deezer is 16-bit, so it has no step unless 16-bit is allowed
	steps, missing = Custom(FLAC24, Options{}, []string{"deezer", "tidal"})
	if !reflect.DeepEqual(labels(steps), []string{"tidal:hires"}) || !reflect.DeepEqual(missing, []string{"deezer"}) {
		t.Fatalf("flac24: steps %v missing %v", labels(steps), missing)
	}
}

func TestCustomIgnoresDisabledAndUnknown(t *testing.T) {
	steps, missing := Custom(MP3, Options{Disabled: map[string]bool{"youtube": true}}, []string{"youtube", "soulseek"})
	if !reflect.DeepEqual(labels(steps), []string{"youtube:"}) || !reflect.DeepEqual(missing, []string{"soulseek"}) {
		t.Fatalf("steps %v missing %v", labels(steps), missing)
	}
}

// The owner's source matrix (2026-12-19), within what the free gateway serves: Deezer 16-bit and
// MP3; TIDAL 24/16-bit and AAC; Qobuz 24/16-bit and MP3; Amazon 24/16-bit and Opus; Apple ALAC
// (FLAC by lossless conversion) and AAC. Every other target is made from the source's lossless file.
func TestSourceMatrix(t *testing.T) {
	m := map[string]map[Format][]string{
		"tidal": {FLAC: {"tidal:hires", "tidal:lossless"}, FLAC24: {"tidal:hires"}, FLAC16: {"tidal:lossless"},
			ALAC: {"tidal:hires", "tidal:lossless"}, AAC: {"tidal:aac", "tidal:lossless"}, Opus: {"tidal:lossless"}, MP3: {"tidal:lossless"}},
		"amazon": {FLAC: {"amazon:hires", "amazon:lossless"}, FLAC24: {"amazon:hires"}, FLAC16: {"amazon:lossless"},
			ALAC: {"amazon:hires", "amazon:lossless"}, AAC: {"amazon:lossless"}, Opus: {"amazon:opus", "amazon:lossless"}, MP3: {"amazon:lossless"}},
		"qobuz": {FLAC: {"qobuz:hires", "qobuz:lossless"}, FLAC24: {"qobuz:hires"}, FLAC16: {"qobuz:lossless"},
			ALAC: {"qobuz:hires", "qobuz:lossless"}, AAC: {"qobuz:lossless"}, Opus: {"qobuz:lossless"}, MP3: {"qobuz:mp3", "qobuz:lossless"}},
		"deezer": {FLAC: {"deezer:lossless"}, FLAC24: {}, FLAC16: {"deezer:lossless"}, ALAC: {"deezer:lossless"},
			AAC: {"deezer:lossless"}, Opus: {"deezer:lossless"}, MP3: {"deezer:mp3", "deezer:lossless"}},
		"apple": {FLAC: {"apple:lossless"}, FLAC24: {"apple:lossless"}, FLAC16: {"apple:lossless"}, ALAC: {"apple:lossless"},
			AAC: {"apple:aac", "apple:lossless"}, Opus: {"apple:lossless"}, MP3: {"apple:lossless"}},
		"netease":  {FLAC: {"netease:"}, FLAC24: {}, FLAC16: {"netease:"}, ALAC: {"netease:"}, AAC: {"netease:"}, Opus: {"netease:"}, MP3: {"netease:"}},
		"youtube":  {FLAC: {}, FLAC24: {}, FLAC16: {}, ALAC: {}, AAC: {}, Opus: {"youtube:"}, MP3: {"youtube:"}},
		"jiosaavn": {FLAC: {}, FLAC24: {}, FLAC16: {}, ALAC: {}, AAC: {}, Opus: {}, MP3: {"jiosaavn:"}},
	}
	for src, byFmt := range m {
		for f, want := range byFmt {
			got := labels(sourceSteps(f, Options{}, src))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s: got %v want %v", src, f, got, want)
			}
		}
	}
	for _, s := range sourceSteps(FLAC, Options{}, "apple") {
		if !s.NeedsApple {
			t.Fatal("apple step without NeedsApple: the Apple id is never looked up")
		}
	}
	// 16-bit allowed: 24-bit targets also take the 16-bit sources
	if got := labels(sourceSteps(FLAC24, Options{Allow16: true}, "deezer")); !reflect.DeepEqual(got, []string{"deezer:lossless"}) {
		t.Errorf("flac24+16 deezer: %v", got)
	}
	if got := labels(sourceSteps(FLAC24, Options{Allow16: true}, "tidal")); !reflect.DeepEqual(got, []string{"tidal:hires", "tidal:lossless"}) {
		t.Errorf("flac24+16 tidal: %v", got)
	}
	if len(sourceSteps(FLAC, Options{}, "soulseek")) != 0 {
		t.Fatal("an unknown source has steps")
	}
}

// Every gateway step asks for a quality the free gateway accepts (freelane freeQualities).
func TestCustomStepsUseGatewayQualities(t *testing.T) {
	ok := map[string][]string{"deezer": {"lossless", "mp3"}, "tidal": {"lossless", "hires", "aac"},
		"amazon": {"hires", "lossless", "opus"}, "apple": {"lossless", "aac"}, "qobuz": {"hires", "lossless", "mp3"}}
	for _, f := range []Format{FLAC, FLAC24, FLAC16, ALAC, AAC, Opus, MP3} {
		for _, src := range Sources {
			for _, s := range sourceSteps(f, Options{Allow16: true}, src) {
				if s.Kind == Gateway && !contains(ok[s.Service], s.Quality) {
					t.Errorf("%s %s: %s:%s is not served", src, f, s.Service, s.Quality)
				}
			}
		}
	}
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func TestOffers(t *testing.T) {
	cases := map[Format][]string{
		FLAC:   {"tidal", "qobuz", "amazon", "deezer", "apple", "netease"},
		FLAC24: {"tidal", "qobuz", "amazon", "apple"},
		ALAC:   {"tidal", "qobuz", "amazon", "deezer", "apple", "netease"},
		MP3:    {"tidal", "qobuz", "amazon", "deezer", "apple", "netease", "youtube", "jiosaavn"},
		Opus:   {"tidal", "qobuz", "amazon", "deezer", "apple", "netease", "youtube"},
	}
	for f, want := range cases {
		if got := Offers(f, Options{}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v want %v", f, got, want)
		}
	}
}
