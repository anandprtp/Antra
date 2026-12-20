package format

import (
	"reflect"
	"testing"
)

func TestLadders(t *testing.T) {
	flac16 := []Step{
		gw("deezer", "lossless"),
		gw("tidal", "lossless"),
		gw("amazon", "lossless"),
		gw("qobuz", "lossless"),
		{Kind: Direct, Service: "netease"},
	}
	cases := []struct {
		f    Format
		want []Step
	}{
		{FLAC, []Step{
			gw("tidal", "hires"),
			gw("qobuz", "hires"),
			gw("amazon", "hires"),
			gw("deezer", "lossless"),
			gw("tidal", "lossless"),
			gw("amazon", "lossless"),
			gw("qobuz", "lossless"),
			{Kind: Direct, Service: "netease"},
		}},
		{FLAC16, flac16},
		{ALAC, append([]Step{{Kind: Gateway, Service: "apple", Quality: "lossless", NeedsApple: true}}, flac16...)},
		{AAC, append([]Step{
			{Kind: Gateway, Service: "apple", Quality: "aac", NeedsApple: true},
			gw("tidal", "aac"),
		}, flac16...)},
		{Opus, append(append([]Step{gw("amazon", "opus")}, flac16...), Step{Kind: Direct, Service: "youtube"})},
		{MP3, []Step{
			gw("deezer", "mp3"),
			gw("qobuz", "mp3"),
			{Kind: Direct, Service: "netease"},
			gw("deezer", "lossless"),
			gw("tidal", "lossless"),
			gw("amazon", "lossless"),
			gw("qobuz", "lossless"),
			{Kind: Direct, Service: "youtube"},
			{Kind: Direct, Service: "jiosaavn"},
		}},
	}
	for _, c := range cases {
		got := Ladder(c.f, Options{Allow16: true})
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Ladder(%s) =\n %+v\nwant\n %+v", c.f, got, c.want)
		}
	}
}

func TestFLAC24Ladder(t *testing.T) {
	hires := []Step{gw("tidal", "hires"), gw("qobuz", "hires"), gw("amazon", "hires")}
	if got := Ladder(FLAC24, Options{Allow16: false}); !reflect.DeepEqual(got, hires) {
		t.Errorf("flac24 without Allow16 = %+v, want the three hires steps", got)
	}
	want := append(append([]Step{}, hires...), Ladder(FLAC16, Options{})...)
	if got := Ladder(FLAC24, Options{Allow16: true}); !reflect.DeepEqual(got, want) {
		t.Errorf("flac24 with Allow16 = %+v, want %+v", got, want)
	}
}

func TestYouTubeOnlyInOpusAndMP3(t *testing.T) {
	for _, f := range []Format{FLAC, FLAC24, FLAC16, ALAC, AAC, Opus, MP3} {
		has := false
		for _, s := range Ladder(f, Options{Allow16: true}) {
			if s.Service == "youtube" {
				has = true
			}
		}
		want := f == Opus || f == MP3
		if has != want {
			t.Errorf("youtube in %s ladder = %v, want %v", f, has, want)
		}
	}
}

func TestParse(t *testing.T) {
	if Parse("") != FLAC || Parse("wav") != FLAC {
		t.Errorf("Parse of empty or unknown should be FLAC")
	}
	if Parse("mp3") != MP3 || Parse("alac") != ALAC {
		t.Errorf("Parse should recognise known formats")
	}
}

func TestExt(t *testing.T) {
	cases := map[Format]string{
		FLAC: ".flac", FLAC24: ".flac", FLAC16: ".flac",
		ALAC: ".m4a", AAC: ".m4a", Opus: ".opus", MP3: ".mp3",
	}
	for f, want := range cases {
		if got := f.Ext(); got != want {
			t.Errorf("%s.Ext() = %q, want %q", f, got, want)
		}
	}
}

func TestLossless(t *testing.T) {
	for _, f := range []Format{FLAC, FLAC24, FLAC16, ALAC} {
		if !f.Lossless() {
			t.Errorf("%s should be lossless", f)
		}
	}
	for _, f := range []Format{AAC, Opus, MP3} {
		if f.Lossless() {
			t.Errorf("%s should not be lossless", f)
		}
	}
}

func TestDisabledSources(t *testing.T) {
	dis := map[string]bool{"tidal": true, "youtube": true}
	for _, f := range []Format{FLAC, FLAC24, FLAC16, ALAC, AAC, Opus, MP3} {
		var want []Step
		for _, s := range Ladder(f, Options{Allow16: true}) {
			if s.Service != "tidal" && s.Service != "youtube" {
				want = append(want, s)
			}
		}
		if got := Ladder(f, Options{Allow16: true, Disabled: dis}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v want %+v", f, got, want)
		}
		if got, want := Ladder(f, Options{Allow16: true, Disabled: map[string]bool{}}), Ladder(f, Options{Allow16: true}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: empty set changed the ladder", f)
		}
	}
	all := map[string]bool{"deezer": true, "tidal": true, "amazon": true, "apple": true, "netease": true, "youtube": true, "jiosaavn": true, "qobuz": true}
	if got := Ladder(MP3, Options{Disabled: all}); len(got) != 0 {
		t.Errorf("everything disabled: %+v", got)
	}
}
