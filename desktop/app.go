package main

import (
	"context"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/account"
)

// App is the home for every binding the frontend calls.
type App struct {
	ctx context.Context

	acctMu sync.Mutex
	acc    *accountState

	// Test seams; nil means the real thing.
	startLogin func(context.Context) (account.Code, error)
	pollLogin  func(context.Context, string) (string, error)
	now        func() time.Time
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// Version is shown on the placeholder page.
func (a *App) Version() string { return "3.0.0-dev" }
