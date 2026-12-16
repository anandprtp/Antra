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
		OnShutdown: func(context.Context) { app.closeQueue() },
		Bind:       []interface{}{app},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}

// frameless: Windows and Linux get the title strip's own buttons; macOS keeps its native traffic lights (hidden-inset bar).
func frameless(goos string) bool { return goos != "darwin" }
