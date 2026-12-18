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
	steps, missing := Custom(FLAC, Options{Allow16: true}, []string{"youtube", "apple", "jiosaavn"})
	if len(steps) != 0 || !reflect.DeepEqual(missing, []string{"youtube", "apple", "jiosaavn"}) {
		t.Fatalf("steps %v missing %v", labels(steps), missing)
	}
	// 24-bit only: Deezer is 16-bit, so it has no step unless 16-bit is allowed
	steps, missing = Custom(FLAC24, Options{}, []string{"deezer", "tidal"})
	if !reflect.DeepEqual(labels(steps), []string{"tidal:hires"}) || !reflect.DeepEqual(missing, []string{"deezer"}) {
		t.Fatalf("flac24: steps %v missing %v", labels(steps), missing)
	}
}

func TestCustomIgnoresDisabledAndUnknown(t *testing.T) {
	steps, missing := Custom(MP3, Options{Disabled: map[string]bool{"youtube": true}}, []string{"youtube", "qobuz"})
	if !reflect.DeepEqual(labels(steps), []string{"youtube:"}) || !reflect.DeepEqual(missing, []string{"qobuz"}) {
		t.Fatalf("steps %v missing %v", labels(steps), missing)
	}
}

func TestOffers(t *testing.T) {
	cases := map[Format][]string{
		FLAC:   {"tidal", "amazon", "deezer", "netease"},
		FLAC24: {"tidal", "amazon"},
		ALAC:   {"tidal", "amazon", "deezer", "apple", "netease"},
		MP3:    {"tidal", "amazon", "deezer", "netease", "youtube", "jiosaavn"},
		Opus:   {"tidal", "amazon", "deezer", "netease", "youtube"},
	}
	for f, want := range cases {
		if got := Offers(f, Options{}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v want %v", f, got, want)
		}
	}
	for _, s := range Sources {
		if s == "qobuz" {
			t.Fatal("qobuz is not a v3 source")
		}
	}
}
