# Molt desktop interface

For people who prefer not to use a terminal. Run `molt gui`; it opens your browser to a page served by Molt itself, on this computer only. It is a second frontend on the same engine as the CLI, so it cannot behave differently.

The code is in `internal/gui`: a small HTTP server (standard library only) with an embedded page (`internal/gui/web`, plain HTML, CSS and JavaScript, no build step, no network access).

The page is split into small files: `css/` holds tokens, base styles, layout and components; `js/core/` holds the API client, DOM helpers, state, router and the application frame (sidebar, status strip, log, theme and the `Ctrl+K` command palette); `js/views/` holds one file per screen. Views register by name and move with `go("name")`, so they never import each other. JavaScript uses native ES modules, so nothing needs bundling. Rebuild the binary after changing a file, because the files are embedded.

Format and lint the page with `make fmt-web` and `make lint-web` (Prettier and oxlint, installed through pnpm from `package.json`).

## Screens

On the old computer: **Scan**, **Health check** (doctor findings as plain language cards), **Choose** (a checklist grouped by plugin, saved to the bundle as you tick), **Done** (where the bundle is and what to do next).

On the new computer: **Open bundle** (with a folder browser), **Review** (Will be installed, Needs you, Already here), **Install** (live progress, a practice run, Stop, and Try again, which resumes from the journal), then a summary with the manual steps left.

**Share over Wi-Fi** (old computer, last page, sends the bundle and the caches) starts a share server and shows an address and a code. **Get downloads from my old computer** (new computer, open page) finds the old computer (or takes its address), takes them, lists what is offered and where each folder will go, and copies with a progress bar, a practice run and resume. See the security notes in [SECURITY.md](../SECURITY.md).

## Security

- Listens on 127.0.0.1 only, on a free port.
- Every API call needs a random token. It is printed in the address and travels in the URL fragment, which browsers never send over the network, and the page removes it from the address bar.
- Requests whose Host is not a loopback name are refused, which stops DNS rebinding. Writes need a JSON content type, which a web form cannot send.
- A strict Content Security Policy: scripts and styles only from Molt itself, nothing from the network.
- The page never sends what to run. Apply reads the bundle on the server and plans it again there.
- One scan or install runs at a time.

## Rules

- No logic in the page. Everything goes through `internal/engine`.
- Text that comes from the machine is inserted with `textContent`, never as HTML.
- Plugins do not ship UI. The page shows every plugin from its `Info` and its items, so community plugins work with no frontend code.

## The native window

`gui/native` shows the same pages in a window of their own using [Wails](https://wails.io), through `Server.NativeHandler`, with no network port. It is a separate Go module so Wails never reaches the main build. It is built with Wails v3 and runs on Windows, where releases ship it as `molt-gui`; see [gui/native/README.md](native/README.md). The local server came first because it needs no extra toolchain, adds no dependency, and can be tested anywhere.
