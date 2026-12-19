package main

import (
	"context"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/account"
	"github.com/anandprtp/Antra/desktop/internal/browserlogin"
	"github.com/anandprtp/Antra/desktop/internal/direct"
	"github.com/anandprtp/Antra/desktop/internal/links"
	"github.com/anandprtp/Antra/desktop/internal/lyrics"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// App is the home for every binding the frontend calls.
type App struct {
	ctx context.Context

	acctMu sync.Mutex
	acc    *accountState

	dlMu     sync.Mutex
	dlCancel context.CancelFunc

	prevMu   sync.Mutex
	previews map[string]*meta.Release // the last preview only, keyed by opaque id
	loaders  map[links.Service]meta.Loader
	prevRun  *previewRun // the running preview, for CancelPreview

	// Test seams; nil means the real thing.
	startLogin func(context.Context) (account.Code, error)
	pollLogin  func(context.Context, string) (string, error)
	now        func() time.Time
	httpc      *http.Client // short-link resolve; nil = meta.Client()
	emit       func(name string, data any)
	dz         *meta.Deezer                             // Deezer used by enrich
	directSrc  map[string]direct.Source                 // direct audio sources; nil = YouTube Music, JioSaavn, NetEase
	lyr        *lyrics.Fetcher                          // lyrics chain; nil = the real providers and the gateway
	exports    exportSource                             // nil = the queue
	saveFile   func(title, name string) (string, error) // save dialog; nil = the native one
	openURL    func(string)                             // nil = the OS browser

	updOnce sync.Once
	upd     *updater // in-app updates (app_update.go)
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.useSpotifyGuess()
	a.startAutoSyncTicker(ctx)
	a.startUpdates(ctx)
	go browserlogin.SweepStale(os.TempDir()) // sign-in profiles left by a quit mid login (no login runs yet)
}

// Version is shown on the placeholder page.
// version is set by release builds: -ldflags "-X main.version=<tag without v>".
var version = "3.0.0-dev"

func (a *App) Version() string { return version }
