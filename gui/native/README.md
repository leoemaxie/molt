# Molt Native Desktop Wrapper (`molt-gui`)

Runs the `molt gui` interface in a standalone desktop window using [Wails v3](https://wails.io) (~50 lines of Go). The UI assets and core engine are shared with `molt gui`, guaranteeing identical behavior. Wails uses the OS-native webview (WebView2 on Windows, WKWebView on macOS, WebKitGTK on Linux) with no bundled browser runtime.

This directory is an isolated Go module so Wails dependencies never enter the core CLI build.

## Building

Requires Go 1.26+ (no C compiler required on Windows):

```sh
cd gui/native
go mod tidy
go build -tags production -ldflags "-H windowsgui -s -w" -o molt-gui.exe .
```

- `-H windowsgui` suppresses the console window on Windows. `wails3 build` is also supported.
- On macOS and Linux, omit `-H windowsgui` (Linux requires WebKitGTK development libraries).

## Status

Verified on Windows 11 (Wails v3.1.0, WebView2 158) with unit tests covering `Server.NativeHandler` (token delivery and host validation). macOS and Linux targets compile against the same code and await native hardware verification.

## Differences from `molt gui`

- **No network port:** Requests are handled in-process via `Server.NativeHandler` under `wails.localhost` (Windows) or `wails` (macOS/Linux); non-matching hosts are rejected.
- **Token delivery:** The per-session auth token is injected into `index.html` via a `<meta>` tag rather than a URL fragment.
- **Default bundle path:** Defaults to `~/molt-bundle` since GUI-launched apps do not inherit a shell working directory.
