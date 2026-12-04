module github.com/leoemaxie/molt/gui/native

go 1.26.0

require (
	github.com/leoemaxie/molt v0.0.0
	github.com/wailsapp/wails/v3 v3.1.0
)

require (
	github.com/coder/websocket v1.8.14 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/term v0.46.0 // indirect
)

// Build against the checkout this file lives in. Run "go mod tidy" once to
// fill in go.sum and the indirect requirements.
replace github.com/leoemaxie/molt => ../..
