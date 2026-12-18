package main

import (
	"context"
	"embed"
	"os"
	"runtime"

	"github.com/anandprtp/Antra/desktop/internal/applog"
	"github.com/anandprtp/Antra/desktop/internal/locallib"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	applog.Install()
	applyDevOverrides(os.Getenv)
	app := NewApp()
	app.wire()
	err := wails.Run(&options.App{
		Title:     "Antra",
		Width:     1100,
		Height:    720,
		MinWidth:  720,
		MinHeight: 480,
		Frameless: frameless(runtime.GOOS),
		Mac:       &mac.Options{TitleBar: mac.TitleBarHiddenInset()}, // macOS keeps its traffic lights over the strip
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: locallib.Media(app.localRoot), // /local/a/<id>, /local/i/<id>
		},
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
		OnStartup:   func(ctx context.Context) { app.startup(ctx); registerFileDrop(ctx) },
		OnShutdown:  func(context.Context) { app.shutdown() },
		Bind:        []interface{}{app},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}

// wire connects the seams the C7 tasks left: a Wails file drop goes to the analyzer, and
// Downloaded Music ids open in it (only files inside the library, via locallib's confinement).
func (a *App) wire() {
	onFileDrop = a.setDroppedFiles
	a.setLocalResolver(func(id string) (string, error) { return locallib.Default().Path(a.localRoot(), id) })
}

// shutdown ends a running browser login first (the browser is killed, its temp profile removed), then saves the queue.
func (a *App) shutdown() { a.stopBrowserLogin(); a.closeQueue() }

// frameless: Windows and Linux get the title strip's own buttons; macOS keeps its native traffic lights (hidden-inset bar).
func frameless(goos string) bool { return goos != "darwin" }
