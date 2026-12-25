# Molt Desktop Interface

Molt includes a local graphical interface (`molt gui`) for users who prefer a visual workflow over the terminal. It wraps the same `internal/engine` package as the CLI, guaranteeing identical behavior.

## Architecture

- **Backend (`internal/gui`):** Standard-library HTTP server bound exclusively to `127.0.0.1` on an ephemeral port.
- **Frontend (`internal/gui/web`):** Embedded plain HTML, CSS, and native ES modules with zero build step and zero external network requests.
  - `css/`: Design tokens, base styles, layout, and component styles.
  - `js/core/`: API client, DOM helpers, state management, router, and application shell (sidebar, status bar, log drawer, theme switcher, `Ctrl+K` command palette).
  - `js/views/`: Self-contained screen modules registered by name (`go("name")`), avoiding cross-view imports.

After modifying files in `internal/gui/web`, run `make fmt-web` and `make lint-web` (Prettier and oxlint via pnpm) and rebuild the Go binary so updated assets are embedded.

## Views

- **Source machine:** **Scan** → **Health check** (`doctor` findings) → **Choose** (filterable checklist persisted to `molt.toml`) → **Done** (bundle path and **Share over Wi-Fi**).
- **Target machine:** **Open bundle** (local folder browser or **Get downloads from old computer**) → **Review** (*Will install*, *Manual steps*, *Already installed*) → **Install** (live progress, dry-run mode, stop, and journal-backed resume) → **Summary** (interactive manual-step checklist).

## Security model

- **Loopback only:** Binds to `127.0.0.1` and rejects non-loopback `Host` headers to prevent DNS rebinding.
- **Per-session auth token:** Generated at startup and passed via the URL fragment (never sent over the network, stripped from browser history on load). Required on every API request.
- **CSRF & XSS protection:** Mutating endpoints require `application/json`; strict Content Security Policy blocks external scripts/styles; all machine-sourced strings render via `textContent`.
- **Server-side authority:** The frontend never submits arbitrary commands. `apply` re-reads and re-plans the bundle on the server. Only one scan or apply job runs at a time.

## Extension rules

- Keep business logic in `internal/engine`, not in the frontend.
- Plugins do not ship custom UI; every plugin renders automatically from its `Info` metadata and manifest items.

## Native desktop wrapper (`gui/native`)

`gui/native` embeds the same web assets in a standalone window using [Wails v3](https://wails.io) via `Server.NativeHandler` with no network port. It lives in a separate Go module to keep Wails out of the core CLI binary. Windows releases ship it as `molt-gui`; see [gui/native/README.md](native/README.md).
