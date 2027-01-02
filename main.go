package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed frontend
var assets embed.FS

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	dataDir := filepath.Join(home, "Library", "Application Support", "sarban")
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		runHook(socketPath(dataDir))
		return
	}
	// macOS can start the app with its own flags, so other flags open the window.
	if len(os.Args) > 1 && (!strings.HasPrefix(os.Args[1], "-") || os.Args[1] == "--help" || os.Args[1] == "-h") {
		os.Exit(runCLI(cliSocketPath(dataDir), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	frontend, err := fs.Sub(assets, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := newApp(home, dataDir)
	background := slices.Contains(os.Args[1:], "--background")
	err = wails.Run(&options.App{
		Title:             "Sarban",
		Width:             1080,
		Height:            760,
		MinWidth:          440,
		MinHeight:         420,
		StartHidden:       true,
		HideWindowOnClose: true, // the menu bar icon and the signals continue
		AssetServer:       &assetserver.Options{Assets: frontend},
		Bind:              []any{app},
		OnStartup:         app.startup,
		OnShutdown:        func(context.Context) { updateLight("") },
		OnDomReady: func(ctx context.Context) {
			if !background {
				runtime.WindowShow(ctx)
			}
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "com.mort3za.sarban",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) { app.menuAction("show") },
		},
		Mac: &mac.Options{TitleBar: mac.TitleBarHiddenInset()},
	})
	if err != nil {
		log.Fatal(err)
	}
}
