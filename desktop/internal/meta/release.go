package meta

import (
	"context"

	"github.com/anandprtp/Antra/desktop/internal/links"
)

// Release is one album, playlist or single track as loaded from a link.
type Release struct {
	Service       links.Service
	Kind          links.Kind
	Title, Artist string
	ArtURL, Date  string
	Tracks        []Track
	Truncated     bool   // a cap or a failed page cut the list
	Note          string // why, when Truncated
	Link          string // the link the release was loaded from (history, auto-sync, re-queue)
}

// Loader turns a parsed link into a Release.
type Loader interface {
	Load(ctx context.Context, l links.Link) (Release, error)
}

const (
	maxTracks = 5000
	maxPages  = 200
)
