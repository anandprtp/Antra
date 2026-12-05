package links

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	ok := []struct {
		in      string
		svc     Service
		kind    Kind
		id, reg string
	}{
		{"https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC?si=x", Spotify, Track, "4uLU6hMCjMI75M1A2tKUQC", ""},
		{"https://open.spotify.com/album/1ATL5GLyefJaxhQzSPVrLX", Spotify, Album, "1ATL5GLyefJaxhQzSPVrLX", ""},
		{"https://open.spotify.com/intl-es/album/1ATL5GLyefJaxhQzSPVrLX", Spotify, Album, "1ATL5GLyefJaxhQzSPVrLX", "es"},
		{"https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M", Spotify, Playlist, "37i9dQZF1DXcBWIGoYBM5M", ""},
		{"spotify:track:4uLU6hMCjMI75M1A2tKUQC", Spotify, Track, "4uLU6hMCjMI75M1A2tKUQC", ""},
		{"https://music.apple.com/us/album/scorpion/1418213110", Apple, Album, "1418213110", "us"},
		{"https://music.apple.com/gb/album/gods-plan/1418213110?i=1418213269", Apple, Track, "1418213269", "gb"},
		{"https://music.apple.com/us/playlist/todays-hits/pl.f4d106fed2bd41149aaacabb233eb5eb", Apple, Playlist, "pl.f4d106fed2bd41149aaacabb233eb5eb", "us"},
		{"https://music.amazon.com/albums/B00122DF16", Amazon, Album, "B00122DF16", "com"},
		{"https://music.amazon.co.uk/tracks/B002CO12RW", Amazon, Track, "B002CO12RW", "co.uk"},
		{"https://music.amazon.de/playlists/B07ABCDEFG", Amazon, Playlist, "B07ABCDEFG", "de"},
		{"https://music.amazon.com/albums/B00122DF16?trackAsin=B00122ERNQ", Amazon, Track, "B00122ERNQ", "com"},
		{"https://tidal.com/album/467147020/track/99", Tidal, Album, "467147020", ""},
		{"https://tidal.com/album/123/456", Tidal, Album, "456", ""},
		{"https://soundcloud.com/büro-x/straße-1", SoundCloud, Track, "büro-x/straße-1", ""},
		{"https://tidal.com/browse/album/467147020", Tidal, Album, "467147020", ""},
		{"https://tidal.com/album/a-couple-minutes-a-colors-show/467147020", Tidal, Album, "467147020", ""},
		{"https://listen.tidal.com/track/86902347", Tidal, Track, "86902347", ""},
		{"https://tidal.com/playlist/36ea71a8-445e-41a4-82ab-6628c581535d", Tidal, Playlist, "36ea71a8-445e-41a4-82ab-6628c581535d", ""},
		{"https://open.qobuz.com/album/0060254708925", Qobuz, Album, "0060254708925", ""},
		{"https://www.qobuz.com/us-en/album/stars-anne-wilson/emospe4d2uebu", Qobuz, Album, "emospe4d2uebu", "us-en"},
		{"https://www.deezer.com/en/album/53105092", Deezer, Album, "53105092", ""},
		{"https://deezer.com/track/3135556", Deezer, Track, "3135556", ""},
		{"https://www.deezer.com/fr/playlist/1313621735", Deezer, Playlist, "1313621735", ""},
		{"https://soundcloud.com/some-user/some-track?utm=1", SoundCloud, Track, "some-user/some-track", ""},
		{"https://soundcloud.com/some-user/sets/my-set", SoundCloud, Playlist, "some-user/sets/my-set", ""},
		{"https://music.youtube.com/watch?v=dQw4w9WgXcQ&list=RDAMVM", YouTubeMusic, Track, "dQw4w9WgXcQ", ""},
		{"https://music.youtube.com/playlist?list=PLabc123", YouTubeMusic, Playlist, "PLabc123", ""},
		{"https://music.youtube.com/playlist?list=OLAK5uy_kAbCdEf", YouTubeMusic, Album, "OLAK5uy_kAbCdEf", ""},
	}
	for _, c := range ok {
		l, err := Parse(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if l.Service != c.svc || l.Kind != c.kind || l.ID != c.id || l.Region != c.reg || l.Raw != c.in {
			t.Errorf("%s: got %+v", c.in, l)
		}
	}

	for _, in := range []string{
		"https://open.spotify.com/collection/tracks",
		"https://open.spotify.com/show/4rOoJ6Egrf8K2IrywzwOMk",
		"https://open.spotify.com/episode/4rOoJ6Egrf8K2IrywzwOMk",
		"https://open.spotify.com/artist/4rOoJ6Egrf8K2IrywzwOMk",
		"spotify:artist:4rOoJ6Egrf8K2IrywzwOMk",
		"https://music.apple.com/us/library/albums",
		"https://music.apple.com/library/playlists",
	} {
		l, err := Parse(in)
		if err != nil || l.Kind != Unsupported || l.Note == "" {
			t.Errorf("%s: want Unsupported with Note, got %+v err=%v", in, l, err)
		}
	}

	for _, in := range []string{
		"https://evilspotify.com/track/4uLU6hMCjMI75M1A2tKUQC",
		"https://open.spotify.com.evil.tld/track/4uLU6hMCjMI75M1A2tKUQC",
		"https://user@open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC",
		"ftp://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC",
		"javascript:alert(1)",
		"https://open.spotify.com/track/",
		"https://open.spotify.com/track",
		"https://www.deezer.com/en/album/",
		"https://music.apple.com/us/album/x",
		"https://music.amazon.evil.com/albums/B00122DF16",
		"hello",
		"",
	} {
		if l, err := Parse(in); err == nil {
			t.Errorf("%q: want error, got %+v", in, l)
		}
	}
}

func TestSplit(t *testing.T) {
	a := "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC"
	b := "https://www.deezer.com/album/53105092"
	c := "https://tidal.com/album/467147020"
	text := a + " hello\n" + b + "\n  " + c + " " + a + "?si=dup"
	links, junk := Split(text)
	if len(links) != 3 || len(junk) != 1 {
		t.Fatalf("links=%d junk=%v", len(links), junk)
	}

	var sb strings.Builder
	for i := 0; i < 51; i++ {
		fmt.Fprintf(&sb, "https://www.deezer.com/track/%d ", 1000+i)
	}
	links, junk = Split(sb.String())
	if len(links) != 50 || len(junk) != 1 || !strings.Contains(junk[0], "50") {
		t.Fatalf("links=%d junk=%v", len(links), junk)
	}
}

type fakeNet struct {
	redirects map[string]string // url -> location
	hits      map[string]int
}

func (f *fakeNet) RoundTrip(r *http.Request) (*http.Response, error) {
	f.hits[r.URL.Host]++
	resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
	if loc, ok := f.redirects[r.URL.String()]; ok {
		resp.StatusCode = 302
		resp.Header.Set("Location", loc)
	}
	return resp, nil
}

func TestResolveAllowList(t *testing.T) {
	run := func(red map[string]string, raw string) (Link, error, map[string]int) {
		f := &fakeNet{redirects: red, hits: map[string]int{}}
		l, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		l, err = Resolve(context.Background(), &http.Client{Transport: f}, l)
		return l, err, f.hits
	}

	l, err, _ := run(map[string]string{"https://link.deezer.com/s/abc": "https://www.deezer.com/track/1"}, "https://link.deezer.com/s/abc")
	if err != nil || l.Service != Deezer || l.Kind != Track || l.ID != "1" {
		t.Fatalf("got %+v err=%v", l, err)
	}

	_, err, hits := run(map[string]string{"https://link.deezer.com/s/abc": "https://evil.example/x"}, "https://link.deezer.com/s/abc")
	if err == nil || hits["evil.example"] != 0 {
		t.Fatalf("err=%v hits=%v", err, hits)
	}

	// a Deezer short link may not hop to another service's host
	_, err, hits = run(map[string]string{"https://link.deezer.com/s/abc": "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC"}, "https://link.deezer.com/s/abc")
	if err == nil || hits["open.spotify.com"] != 0 {
		t.Fatalf("cross-service: err=%v hits=%v", err, hits)
	}

	// 5 redirects then success is fine, 6 is refused
	chain := func(n int) map[string]string {
		m := map[string]string{}
		cur := "https://link.deezer.com/s/0"
		for i := 1; i < n; i++ {
			next := fmt.Sprintf("https://link.deezer.com/s/%d", i)
			m[cur], cur = next, next
		}
		m[cur] = "https://www.deezer.com/track/9"
		return m
	}
	if l, err, _ = run(chain(5), "https://link.deezer.com/s/0"); err != nil || l.ID != "9" {
		t.Fatalf("5 hops: %+v %v", l, err)
	}
	if _, err, _ = run(chain(6), "https://link.deezer.com/s/0"); err == nil {
		t.Fatal("6 hops should be refused")
	}

	// non-short link passes through untouched
	d, _ := Parse("https://www.deezer.com/track/5")
	if got, err := Resolve(context.Background(), &http.Client{Transport: &fakeNet{hits: map[string]int{}}}, d); err != nil || got != d {
		t.Fatalf("passthrough: %+v %v", got, err)
	}
}

func TestResolveEveryShortHost(t *testing.T) {
	cases := []struct{ short, final string }{
		{"https://link.deezer.com/s/a", "https://www.deezer.com/track/1"},
		{"https://deezer.page.link/a", "https://www.deezer.com/track/1"},
		{"https://spotify.link/a", "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC"},
		{"https://on.soundcloud.com/a", "https://soundcloud.com/u/t"},
		{"https://tidal.link/a", "https://tidal.com/track/1"},
	}
	for _, c := range cases {
		f := &fakeNet{redirects: map[string]string{c.short: c.final}, hits: map[string]int{}}
		l, _ := Parse(c.short)
		got, err := Resolve(context.Background(), &http.Client{Transport: f}, l)
		if err != nil || got.Kind != Track || got.Raw != c.short {
			t.Errorf("%s: %+v %v", c.short, got, err)
		}
	}
	// spotify.link -> spotify.app.link -> open.spotify.com
	f := &fakeNet{redirects: map[string]string{
		"https://spotify.link/a":     "https://spotify.app.link/b",
		"https://spotify.app.link/b": "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC",
	}, hits: map[string]int{}}
	l, _ := Parse("https://spotify.link/a")
	if got, err := Resolve(context.Background(), &http.Client{Transport: f}, l); err != nil || got.ID != "4uLU6hMCjMI75M1A2tKUQC" {
		t.Fatalf("two-step: %+v %v", got, err)
	}
	// https -> http downgrade refused
	f = &fakeNet{redirects: map[string]string{"https://link.deezer.com/s/a": "http://www.deezer.com/track/1"}, hits: map[string]int{}}
	l, _ = Parse("https://link.deezer.com/s/a")
	if _, err := Resolve(context.Background(), &http.Client{Transport: f}, l); err == nil {
		t.Fatal("downgrade should be refused")
	}
}

func TestResolveHTTPSOnly(t *testing.T) {
	// a pasted http:// short link is requested over https
	f := &fakeNet{redirects: map[string]string{"https://link.deezer.com/s/a": "https://www.deezer.com/track/1"}, hits: map[string]int{}}
	l, _ := Parse("http://link.deezer.com/s/a")
	if got, err := Resolve(context.Background(), &http.Client{Transport: f}, l); err != nil || got.ID != "1" || got.Raw != "http://link.deezer.com/s/a" {
		t.Fatalf("upgrade: %+v %v", got, err)
	}
	// an http Location is refused, even when the pasted link was http
	f = &fakeNet{redirects: map[string]string{
		"http://link.deezer.com/s/a":  "http://www.deezer.com/track/1",
		"https://link.deezer.com/s/a": "http://www.deezer.com/track/1",
	}, hits: map[string]int{}}
	if _, err := Resolve(context.Background(), &http.Client{Transport: f}, l); err == nil {
		t.Fatal("http hop accepted")
	}
}

func TestAmznToUnsupported(t *testing.T) { // lands on amazon.* product pages, not music
	if _, err := Parse("https://amzn.to/a"); err == nil || !strings.Contains(err.Error(), "unsupported site") {
		t.Fatal(err)
	}
}

func TestSplitJunkPerLine(t *testing.T) {
	long := strings.Repeat("x", 200)
	_, junk := Split("foo bar baz\n" + long)
	if len(junk) != 2 || len([]rune(junk[1])) > 83 {
		t.Fatalf("junk=%q", junk)
	}
}
