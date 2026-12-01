# Molt native window

The same interface as `molt gui`, in its own window instead of a browser tab. It is about 50 lines: the page and the engine are shared, so the two cannot differ. It uses [Wails](https://wails.io) v2, which draws the page with WebView2 on Windows (already part of Windows 10 and 11) and needs no bundled browser.

This folder is a separate Go module so that Wails and its dependencies never reach the main Molt build or the command line binary.

## Build on Windows

Requires Go 1.24 or later. No C compiler is needed on Windows.

```sh
cd gui/native
go mod tidy
go build -tags desktop,production -ldflags "-H windowsgui -s -w" -o molt-gui.exe .
```

`-H windowsgui` stops a console window opening behind the app. The Wails command line tool (`wails build`) also works if you prefer it; it runs the same compile with the same tags.

On macOS and Linux the same command works with the Wails platform requirements (WebKitGTK on Linux), without `-H windowsgui`.

## Status

Written but not yet built or run: the environment that produced it could not download Wails, so this module has not been compiled. Expect the first build to need small fixes. The pieces it depends on are tested: `Server.NativeHandler` (token delivery and host checks) has unit tests, and the pages are exercised in a real browser.

## How it differs from `molt gui`

- No network port at all. Wails answers page and API requests in process, under the host name `wails.localhost` on Windows and `wails` elsewhere. The handler accepts only those names and the loopback names.
- No address bar to carry the token, so `index.html` carries it in a meta tag. It is served only to this window.
- The default bundle folder is `molt-bundle` in your home folder, because a program opened from the Start menu has no useful working folder.
