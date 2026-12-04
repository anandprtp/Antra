package main

import (
	"context"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/account"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// App is the home for every binding the frontend calls.
type App struct {
	ctx context.Context

	acctMu sync.Mutex
	acc    *accountState

	dlMu     sync.Mutex
	dlCancel context.CancelFunc

	// Test seams; nil means the real thing.
	startLogin func(context.Context) (account.Code, error)
	pollLogin  func(context.Context, string) (string, error)
	now        func() time.Time
	fetchTrack func(context.Context, string) (meta.Track, error)
	emit       func(name string, data any)
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// Version is shown on the placeholder page.
func (a *App) Version() string { return "3.0.0-dev" }
