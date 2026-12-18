package main

import (
	"slices"
	"strings"

	"github.com/anandprtp/Antra/desktop/internal/format"
)

// normalizeSources keeps known custom sources once each, in order. Custom mode with no source
// left falls back to auto, so a download never runs with an empty chain.
func (s *Settings) normalizeSources() {
	order := []string{}
	for _, id := range s.SourceOrder {
		if id = strings.ToLower(strings.TrimSpace(id)); slices.Contains(format.Sources, id) && !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	s.SourceOrder = order
	s.SourceMode = oneOf(s.SourceMode, "auto", "auto", "custom")
	if len(order) == 0 {
		s.SourceMode = "auto"
	}
}

// customOrder is the order a job uses: nil in auto mode (the format's ladder).
func (s Settings) customOrder() []string {
	if s.SourceMode != "custom" {
		return nil
	}
	return s.SourceOrder
}

// SourcesFor lists the sources that can give fmt (Settings greys out the others).
func (a *App) SourcesFor(fmt string, allow16 bool) []string {
	out := format.Offers(format.Parse(fmt), format.Options{Allow16: allow16})
	if out == nil {
		out = []string{}
	}
	return out
}
