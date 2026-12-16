package main

import (
	"path/filepath"

	"github.com/anandprtp/Antra/desktop/internal/catalog"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// catalogFor builds a Catalog over the app's shared anonymous Spotify and Apple clients
// (their tokens are cached on them) and the profile folder for the Discover cache.
func (a *App) catalogFor() *catalog.Catalog {
	c := &catalog.Catalog{Now: a.now}
	if sp, ok := a.loaderFor(links.Spotify).(*meta.Spotify); ok {
		c.Spotify = sp
	}
	if ap, ok := a.loaderFor(links.Apple).(*meta.Apple); ok {
		c.Apple = ap
	}
	st := a.Settings()
	c.Storefront, c.PreferExplicit = st.AppleStorefront, st.PreferExplicit
	if s, err := a.acct(); err == nil {
		c.Dir = filepath.Clean(s.dir)
	}
	return c
}

// SearchCatalog searches songs, albums or artists on "spotify" or "apple".
func (a *App) SearchCatalog(query, kind, source string) catalog.SearchResult {
	return a.catalogFor().Search(a.context(), query, kind, source)
}

// ArtistDiscography lists every release of one artist, grouped.
func (a *App) ArtistDiscography(service, artistID string) catalog.Discography {
	return a.catalogFor().Discography(a.context(), service, artistID)
}

// DiscoverRegions lists the Discover regions, "global" first.
func (a *App) DiscoverRegions() []catalog.Region { return catalog.Regions() }

// DiscoverGenres lists Apple Music genres for a region; Spotify has none.
func (a *App) DiscoverGenres(source, region string) []catalog.Genre {
	return a.catalogFor().Genres(a.context(), source, region)
}

// Discover returns the charts of one region (and genre), cached for 3 days.
func (a *App) Discover(source, region, genreID string) catalog.DiscoverResult {
	return a.catalogFor().Discover(a.context(), source, region, genreID)
}
