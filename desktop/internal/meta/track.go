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
}
