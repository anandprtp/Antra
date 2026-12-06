package main

import (
	"context"
	"embed"
	"os"

	"github.com/anandprtp/Antra/desktop/internal/applog"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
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
		Frameless: true, // the title strip draws the window buttons
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnShutdown: func(context.Context) { app.closeQueue() },
		Bind:       []interface{}{app},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
