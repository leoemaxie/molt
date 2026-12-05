/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Command molt-gui runs the Molt interface in a native window. It is a thin
// shell over the same pages and engine as "molt gui", hosted in a WebView
// (WebView2 on Windows, WKWebView on macOS, WebKitGTK on Linux) through
// Wails. It is a separate Go module so that the main module has no
// dependency on Wails.
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/leoemaxie/molt/internal/cli"
	"github.com/leoemaxie/molt/internal/gui"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// A program started from the Start menu has no meaningful working
	// directory, so the default bundle directory is under the home directory.
	bundle := "molt-bundle"
	if home, err := os.UserHomeDir(); err == nil {
		bundle = filepath.Join(home, "molt-bundle")
	}

	srv, err := gui.New(ctx, cli.GUIConfig(bundle))
	if err != nil {
		log.Fatal(err)
	}

	app := application.New(application.Options{
		Name:        "Molt",
		Description: "Move a developer environment to a new computer",
		// There are no static assets. Every request, including the page
		// itself, is answered in process by the Molt handler; nothing listens
		// on a network port.
		Assets:     application.AssetOptions{Handler: srv.NativeHandler(), DisableLogging: true},
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown: cancel,
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Molt",
		Width:            1040,
		Height:           780,
		MinWidth:         640,
		MinHeight:        480,
		BackgroundColour: application.NewRGB(246, 247, 249),
		URL:              "/",
		Windows:          application.WindowsWindow{Theme: application.SystemDefault},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
