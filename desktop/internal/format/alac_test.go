package format

import (
	"reflect"
	"testing"
)

func TestALACDepths(t *testing.T) {
	for s, want := range map[string]Format{"alac24": ALAC24, "alac16": ALAC16, "alac": ALAC} {
		if Parse(s) != want || want.Ext() != ".m4a" || !want.Lossless() {
			t.Errorf("%s: parse %q ext %q lossless %v", s, Parse(s), want.Ext(), want.Lossless())
		}
	}
	for f, b := range map[Format]int{FLAC: 0, ALAC: 0, FLAC24: 24, ALAC24: 24, FLAC16: 16, ALAC16: 16, MP3: 0} {
		if f.Bits() != b {
			t.Errorf("%s.Bits() = %d, want %d", f, f.Bits(), b)
		}
	}
}

func TestALACLadders(t *testing.T) {
	cases := []struct {
		f    Format
		o    Options
		want []string
	}{
		// the 24-bit FLAC sources come before Apple: with the 16-bit fallback on, a 16-bit Apple body
		// would otherwise be kept while a 24-bit one was still available (QA 2026-12-19)
		{ALAC24, Options{}, []string{"tidal:hires", "amazon:hires", "qobuz:hires", "apple:lossless"}},
		{ALAC24, Options{Allow16: true}, []string{"tidal:hires", "amazon:hires", "qobuz:hires", "apple:lossless", "deezer:lossless", "tidal:lossless", "amazon:lossless", "qobuz:lossless", "netease:"}},
		{ALAC16, Options{}, []string{"apple:lossless", "deezer:lossless", "tidal:lossless", "amazon:lossless", "qobuz:lossless", "netease:"}},
	}
	for _, c := range cases {
		if got := labels(Ladder(c.f, c.o)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %+v: got %v want %v", c.f, c.o, got, c.want)
		}
	}
	// a custom order: ALAC at a pinned depth takes what FLAC at that depth takes, Apple included
	for src, want := range map[string][]string{"apple": {"apple:lossless"}, "tidal": {"tidal:hires"}, "amazon": {"amazon:hires"}, "qobuz": {"qobuz:hires"}, "deezer": {}} {
		if got := labels(sourceSteps(ALAC24, Options{}, src)); !reflect.DeepEqual(got, want) {
			t.Errorf("alac24 %s: got %v want %v", src, got, want)
		}
	}
	for src, want := range map[string][]string{"apple": {"apple:lossless"}, "tidal": {"tidal:lossless"}, "deezer": {"deezer:lossless"}, "youtube": {}} {
		if got := labels(sourceSteps(ALAC16, Options{}, src)); !reflect.DeepEqual(got, want) {
			t.Errorf("alac16 %s: got %v want %v", src, got, want)
		}
	}
}
