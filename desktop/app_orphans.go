package main

import (
	"github.com/anandprtp/Antra/desktop/internal/orphans"
)

// DeleteOrphans removes the leftover playlist files of one reported set (opaque id from the
// queue summary) and returns how many were removed. A set works once.
func (a *App) DeleteOrphans(set string) (int, error) {
	return orphans.Delete(set, a.Settings().Library)
}

// DismissOrphans forgets a set without touching any file.
func (a *App) DismissOrphans(set string) { orphans.Dismiss(set) }
