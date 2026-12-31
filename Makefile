# Developer targets. Each one wraps plain `go` commands, so they can also be
# run directly where make is unavailable. Assumes a POSIX shell (sh/Git Bash).
.PHONY: build install test lint fmt-web lint-web cross registry native clean

ifeq ($(OS),Windows_NT)
NATIVE_LDFLAGS := -H windowsgui -s -w
NATIVE_OUT := molt-gui.exe
else
NATIVE_LDFLAGS := -s -w
NATIVE_OUT := molt-gui
endif

build:
	go build -trimpath ./cmd/molt

install:
	go install -trimpath ./cmd/molt

test:
	@out="$$(gofmt -l .)"; test -z "$$out" || (echo "Unformatted files:"; echo "$$out"; exit 1)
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
	go build -C gui/native -tags production -ldflags "$(NATIVE_LDFLAGS)" -o $(NATIVE_OUT) .

clean:
	rm -rf molt molt.exe dist gui/native/molt-gui gui/native/molt-gui.exe
