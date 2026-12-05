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
	Source                 string // service the link came from
	YouTubeID              string // YouTube Music videoId; the only identity such a track has
}
