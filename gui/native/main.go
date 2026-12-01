// Command molt-gui is Molt in its own window, for people who would rather not
// open a browser. It is a thin shell: the same pages and the same engine as
// "molt gui", shown in a native window (WebView2 on Windows) through Wails.
// It lives in its own Go module so the main Molt build stays dependency free.
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/leoemaxie/molt/internal/cli"
	"github.com/leoemaxie/molt/internal/gui"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// A program started from the Start menu has no useful working folder, so
	// the default bundle lives in the home folder.
	bundle := "molt-bundle"
	if home, err := os.UserHomeDir(); err == nil {
		bundle = filepath.Join(home, "molt-bundle")
	}

	srv, err := gui.New(ctx, cli.GUIConfig(bundle))
	if err != nil {
		log.Fatal(err)
	}

	err = wails.Run(&options.App{
		Title:            "Molt",
		Width:            1040,
		Height:           780,
		MinWidth:         640,
		MinHeight:        480,
		BackgroundColour: &options.RGBA{R: 246, G: 247, B: 249, A: 255},
		// No static assets: every request, including the page itself, is
		// answered by the Molt handler, which runs inside this process and
		// listens on no network port.
		AssetServer: &assetserver.Options{Handler: srv.NativeHandler()},
		OnShutdown:  func(context.Context) { cancel() },
		Windows:     &windows.Options{Theme: windows.SystemDefault},
	})
	if err != nil {
		log.Fatal(err)
	}
}
