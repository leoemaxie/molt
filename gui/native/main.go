/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

// Command molt-gui runs the Molt interface in a native window. It is a thin
// shell over the same pages and engine as "molt gui", hosted in a WebView
// (WebView2 on Windows) through Wails. It is a separate Go module so that the
// main module has no dependency on Wails.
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

	err = wails.Run(&options.App{
		Title:            "Molt",
		Width:            1040,
		Height:           780,
		MinWidth:         640,
		MinHeight:        480,
		BackgroundColour: &options.RGBA{R: 246, G: 247, B: 249, A: 255},
		// There are no static assets. Every request, including the page
		// itself, is answered in process by the Molt handler; nothing listens
		// on a network port.
		AssetServer: &assetserver.Options{Handler: srv.NativeHandler()},
		OnShutdown:  func(context.Context) { cancel() },
		Windows:     &windows.Options{Theme: windows.SystemDefault},
	})
	if err != nil {
		log.Fatal(err)
	}
}
