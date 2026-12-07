package main

import (
	"github.com/anandprtp/Antra/desktop/internal/orphans"
	"github.com/anandprtp/Antra/desktop/internal/queue"
)

// DeleteOrphans removes the leftover playlist files of one reported set (opaque id from the
// queue summary) and returns how many were removed. A set works once.
func (a *App) DeleteOrphans(set string) (int, error) {
	n, err := orphans.Delete(set, a.Settings().Library)
	a.withQueue(func(q *queue.Queue) error { q.ForgetOrphans(set, true); return nil })
	return n, err
}

// DismissOrphans forgets a set without touching any file.
func (a *App) DismissOrphans(set string) {
	orphans.Dismiss(set)
	a.withQueue(func(q *queue.Queue) error { q.ForgetOrphans(set, false); return nil })
}
