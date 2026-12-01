module github.com/leoemaxie/molt/gui/native

go 1.24

require (
	github.com/leoemaxie/molt v0.0.0
	github.com/wailsapp/wails/v2 v2.10.2
)

// Build against the checkout this file lives in. Run "go mod tidy" once to
// fill in go.sum and the indirect requirements.
replace github.com/leoemaxie/molt => ../..
