// Package meta holds track metadata and the public lookups that fill it.
package meta

// Track is one song as the download and tagging steps need it.
type Track struct {
	Title, Version, Artist string
	Artists                []string
	Album, AlbumArtist     string
	ISRC, ReleaseDate      string
	Year                   int
	TrackNumber            int
	DiscNumber             int
	DurationMs             int
	DeezerID               string
	Explicit               *bool // nil = the source did not say
	ISRCGuessed            bool  // ISRC came from a search guess, not the source
	RowID                  string
	PreviewURL, ArtURL     string // https only, may be empty
	ArtistImageURL         string // the main artist's picture (Deezer picture_xl), https only, may be empty
	Source                 string // service the link came from
	YouTubeID              string // YouTube Music videoId; the only identity such a track has
	AmazonASIN             string // the track ASIN an Amazon link carries: the Amazon step streams it without an ISRC (v2 amazon_asin)
	QobuzID                string // the track id a Qobuz link carries: the Qobuz step streams that exact edition
	TidalID                string // the track id a TIDAL link carries: the Tidal step streams it without an ISRC lookup

	// Tag fields: filled only from what a loader's payload already carries.
	Genres                []string
	Label, Composer       string
	UPC, ISWC             string
	SpotifyID, AlbumID    string
	TrackTotal, DiscTotal int
	AudioTraits           []string // e.g. "atmos", "lossless" as the service names them
	PlaylistName          string   // playlist loads only
	PlaylistOwner         string
	PlaylistPosition      int    // from 1, in the playlist's own order
	Kind                  string // "track", "album" or "playlist": what was loaded

	Podcast *Episode // set for a podcast episode only
}

// Episode is what a podcast download needs beyond the Track fields.
type Episode struct {
	AudioURL, GUID, ShowName, Publisher, SpotifyID string
	Encrypted                                      bool // Spotify-hosted MP4 that ffmpeg must decrypt
}

// stampRelease fills the fields every loader shares: the kind, the playlist
// name/owner/position, and, for an album, a track total and disc total the
// payload did not state (counted from the tracks that were loaded).
func stampRelease(r Release, kind string) Release {
	disc := 0
	for _, t := range r.Tracks {
		if t.DiscNumber > disc {
			disc = t.DiscNumber
		}
	}
	for i := range r.Tracks {
		t := &r.Tracks[i]
		t.Kind = kind
		switch kind {
		case "playlist":
			t.PlaylistName, t.PlaylistOwner, t.PlaylistPosition = r.Title, r.Artist, i+1
		case "album":
			if t.DiscTotal == 0 {
				t.DiscTotal = disc
			}
			if t.TrackTotal == 0 {
				t.TrackTotal = len(r.Tracks)
			}
		}
	}
	return r
}
