# Developer targets. Each one wraps plain `go` commands, so they can also be
# run directly where make is unavailable.
.PHONY: build test lint fmt-web lint-web cross registry native clean

build:
	go build -trimpath -o molt ./cmd/molt

test:
	go vet ./...
	GOOS=windows go vet ./...
	go test -race ./...

lint:
	golangci-lint run

# Formatting and lint for internal/gui/web. Needs pnpm; install the tools with
# `pnpm install --frozen-lockfile` (add --offline to use only the local store).
# Not part of CI, and the GUI itself has no build step.
fmt-web:
	pnpm run fmt

lint-web:
	pnpm run fmt:check
	pnpm run lint

cross:
	GOOS=windows GOARCH=amd64 go build -trimpath -o dist/molt-windows-amd64.exe ./cmd/molt
	GOOS=windows GOARCH=arm64 go build -trimpath -o dist/molt-windows-arm64.exe ./cmd/molt
	GOOS=linux GOARCH=amd64 go build -trimpath -o dist/molt-linux-amd64 ./cmd/molt
	GOOS=darwin GOARCH=arm64 go build -trimpath -o dist/molt-darwin-arm64 ./cmd/molt

# Regenerate registry/ from plugins/*.toml. Sign it with: molt registry sign registry -key YOUR.key
registry:
	go run ./cmd/molt registry build plugins -out registry -name molt-official

# The native window is a separate module; see gui/native/README.md.
native:
	cd gui/native && go mod tidy && go build -tags production -ldflags "-H windowsgui -s -w" -o molt-gui.exe .

clean:
	rm -rf molt molt.exe dist
