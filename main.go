package main

import (
	"fmt"
	"log"

	"cf-fs-desktop/internal/backend"
	"cf-fs-desktop/internal/rpc"
	"cf-fs-desktop/internal/ui"

	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

var version = "dev"

func main() {
	manager, err := rpc.Start()
	if err != nil {
		log.Fatal(fmt.Errorf("start cf-fs sidecar: %w", err))
	}
	defer manager.Close()
	client := backend.New(manager.Client)
	client.Version = manager.Version
	app := ui.New(client, version)
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "cf-fs", Width: 980, Height: 640, MinWidth: 760, MinHeight: 520, TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 38, Content: native.View(app.View)})
	})
	if err := mygo.App.Run(); err != nil {
		_ = manager.Close()
		log.Fatal(err)
	}
}
