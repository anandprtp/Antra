package main

import (
	"os"
	"path/filepath"

	"github.com/anandprtp/Antra/desktop/internal/library"
	"github.com/anandprtp/Antra/desktop/internal/meta"
	"github.com/anandprtp/Antra/desktop/internal/naming"
)

// previewTracks are the three samples: an album track (disc 2 of 2, so disc handling shows),
// a single, and a playlist track.
func previewTracks() []meta.Track {
	album := meta.Track{
		Title: "Blinding Lights", Artist: "The Weeknd", Artists: []string{"The Weeknd"},
		Album: "After Hours", AlbumArtist: "The Weeknd", Year: 2020, ReleaseDate: "2020-03-20",
		TrackNumber: 9, DiscNumber: 2, DiscTotal: 2, TrackTotal: 14, Kind: "album",
	}
	single := meta.Track{
		Title: "Midnight Sky", Artist: "Aria Vale", Artists: []string{"Aria Vale", "Noor"},
		Album: "Midnight Sky", AlbumArtist: "Aria Vale", Year: 2024, ReleaseDate: "2024-05-03",
		TrackNumber: 1, DiscNumber: 1, DiscTotal: 1, TrackTotal: 1, Kind: "track",
	}
	list := meta.Track{
		Title: "Sunset Drive", Artist: "Kite Club", Artists: []string{"Kite Club"},
		Album: "Coastline", AlbumArtist: "Kite Club", Year: 2022, ReleaseDate: "2022-08-12",
		TrackNumber: 4, DiscNumber: 1, DiscTotal: 1, TrackTotal: 10, Kind: "playlist",
		PlaylistName: "Road Trip", PlaylistOwner: "Antra", PlaylistPosition: 7,
	}
	return []meta.Track{album, single, list}
}

// NamingPreview renders three sample tracks to relative paths with the real naming
// package, placed by the real library code in a scratch folder, so the preview cannot
// drift from what a download does. Invalid prefs are normalized; it never errors
// (an unusable scratch folder gives an empty list).
func (a *App) NamingPreview(p naming.Prefs) []string {
	return renderPreview(naming.Normalize(p), library.Options{PlaylistMode: "playlist_folder", Renumber: true, Prune: "ask"})
}

func renderPreview(p naming.Prefs, o library.Options) []string {
	root, err := os.MkdirTemp("", "antra-preview-")
	if err != nil {
		return []string{}
	}
	defer os.RemoveAll(root)
	o.Root, o.Naming = root, p
	lib, err := library.Open(o)
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, t := range previewTracks() {
		path, _, _, err := lib.Target(t, naming.Output{Ext: ".flac", Bits: 16, Rate: 44100})
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
	}
	return out
}
