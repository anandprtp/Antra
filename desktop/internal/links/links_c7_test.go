package links

import "testing"

func TestParseC7Kinds(t *testing.T) {
	cases := []struct {
		in         string
		svc        Service
		kind       Kind
		id, parent string
		reg        string
	}{
		{"https://open.spotify.com/artist/4rOoJ6Egrf8K2IrywzwOMk", Spotify, Artist, "4rOoJ6Egrf8K2IrywzwOMk", "", ""},
		{"https://open.spotify.com/intl-de/artist/4rOoJ6Egrf8K2IrywzwOMk?si=1", Spotify, Artist, "4rOoJ6Egrf8K2IrywzwOMk", "", "de"},
		{"spotify:artist:4rOoJ6Egrf8K2IrywzwOMk", Spotify, Artist, "4rOoJ6Egrf8K2IrywzwOMk", "", ""},
		{"https://open.spotify.com/collection/tracks", Spotify, Liked, "tracks", "", ""},
		{"https://open.spotify.com/show/5CfCWKI5pZ28U0uOzXkDHe", Spotify, Show, "5CfCWKI5pZ28U0uOzXkDHe", "", ""},
		{"spotify:show:5CfCWKI5pZ28U0uOzXkDHe", Spotify, Show, "5CfCWKI5pZ28U0uOzXkDHe", "", ""},
		{"https://open.spotify.com/episode/512ojhOuo1ktJprKbVcKyQ", Spotify, Episode, "512ojhOuo1ktJprKbVcKyQ", "", ""},
		{"spotify:episode:512ojhOuo1ktJprKbVcKyQ", Spotify, Episode, "512ojhOuo1ktJprKbVcKyQ", "", ""},
		{"https://music.apple.com/us/artist/drake/271256", Apple, Artist, "271256", "", "us"},
		{"https://music.apple.com/library/playlist/p.ldvAkVGCv8GoXP", Apple, LibraryPlaylist, "p.ldvAkVGCv8GoXP", "", ""},
		{"https://music.apple.com/library/songs", Apple, LibrarySongs, "songs", "", ""},
		{"apple-music://library/songs", Apple, LibrarySongs, "songs", "", ""},
		{"apple-music://library/playlist/p.ldvAkVGCv8GoXP", Apple, LibraryPlaylist, "p.ldvAkVGCv8GoXP", "", ""},
		{"https://podcasts.apple.com/us/podcast/the-daily/id1200361736", Apple, Show, "1200361736", "", "us"},
		{"https://podcasts.apple.com/gb/podcast/the-daily/id1200361736?i=1000650001234", Apple, Episode, "1000650001234", "1200361736", "gb"},
		{"https://podcasts.apple.com/podcast/id1200361736", Apple, Show, "1200361736", "", ""},
	}
	for _, c := range cases {
		l, err := Parse(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if l.Service != c.svc || l.Kind != c.kind || l.ID != c.id || l.Parent != c.parent || l.Region != c.reg || l.Raw != c.in || l.Note != "" {
			t.Errorf("%s: got %+v", c.in, l)
		}
	}
	for _, in := range []string{
		"apple-music://library/playlist/",
		"apple-music://library/playlist/p.bad/../x",
		"apple-music://library/albums",
		"apple-music://evil/songs",
		"https://podcasts.apple.com/us/podcast/the-daily/idabc",
		"https://podcasts.apple.com/us/podcast/the-daily/id1200361736?i=12x",
		"https://open.spotify.com/artist/bad-id!",
		"https://open.spotify.com/episode/",
		"spotify:show:",
	} {
		if l, err := Parse(in); err == nil && l.Kind != Unsupported {
			t.Errorf("%s: want error, got %+v", in, l)
		}
	}
}
