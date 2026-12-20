// occtl-gui: app Wails v2 que expone la misma capa app.* que el CLI.
// main.go no construye nada de red: delega en internal/app.
package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	a := &GUI{}
	err := wails.Run(&options.App{
		Title:            "occtl — egress de agentes CLI",
		Width:            980,
		Height:           680,
		BackgroundColour: &options.RGBA{R: 24, G: 24, B: 27, A: 1},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup: a.startup,
		Bind: []interface{}{
			a,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
