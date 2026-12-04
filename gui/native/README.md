# Molt native window

The same interface as `molt gui`, in its own window instead of a browser tab. It is about 50 lines: the page and the engine are shared, so the two cannot differ. It uses [Wails](https://wails.io) v3, which draws the page with WebView2 on Windows (already part of Windows 10 and 11), WKWebView on macOS and WebKitGTK on Linux, and needs no bundled browser.

This folder is a separate Go module so that Wails and its dependencies never reach the main Molt build or the command line binary.

## Build on Windows

Requires Go 1.26 or later. No C compiler is needed on Windows.

```sh
cd gui/native
go mod tidy
go build -tags production -ldflags "-H windowsgui -s -w" -o molt-gui.exe .
```

`-H windowsgui` stops a console window opening behind the app. The Wails command line tool (`wails3 build`) also works if you prefer it.

On macOS and Linux the same command works with the Wails platform requirements (WebKitGTK on Linux), without `-H windowsgui`.

## Status

Built and run on Windows 11 with Wails v3.1.0 and WebView2 158: the window loads the page, its scripts and styles, and the token protected API from the in process handler under `wails.localhost`. `Server.NativeHandler` (token delivery and host checks) has unit tests, and the pages are exercised in a real browser. macOS and Linux builds compile through the same code but have not been run yet.

## How it differs from `molt gui`

- No network port at all. Wails answers page and API requests in process, under the host name `wails.localhost` on Windows and `wails` elsewhere. The handler accepts only those names and the loopback names.
- No address bar to carry the token, so `index.html` carries it in a meta tag. It is served only to this window.
- The default bundle folder is `molt-bundle` in your home folder, because a program opened from the Start menu has no useful working folder.
