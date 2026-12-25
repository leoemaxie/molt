# Security

Molt inspects developer machines and executes installation commands. Its security boundaries are enforced in the core engine rather than left to convention.

## What Molt reads

- Package manager and tool inventory output (e.g., `winget export`, `npm ls`, `git config --global --list`).
- User environment variables and `PATH` entries.
- Explicit configuration files eligible for capture (SSH config, shell profiles, VS Code settings).
- SSH private key headers, solely to detect missing passphrases (key material is never stored or transmitted).
- `.git/config` and `.git/HEAD` inside discovered repositories.

## Hard guarantees

- **No secrets in bundles:** Captured files are scanned for credentials (`internal/secrets`). Files containing suspected secrets are excluded and recorded only as location reminders. Credential-like environment variables and Git settings are recorded by name only.
- **Explicit approval before mutation:** `apply` prompts before making changes and refuses to execute without `--yes` in non-interactive shells. Saved plan IDs (`molt plan -save`) verify that neither the bundle nor machine state drifted before execution.
- **Read-only plugins:** Plugins only propose `Action` values. Only `internal/executor` mutates the host.
- **Zero telemetry:** Molt has no accounts, analytics, or hosted services. Network access is limited to package managers, `git clone`, explicitly requested plugin registries, and opt-in LAN transfers.

## Execution safeguards

- Replacing an existing config file creates a backup at `<file>.molt-backup-<timestamp>`.
- All bundle paths are validated against path traversal; a manifest cannot read or write outside its allowed scope.
- External commands run with deadlines, and Git runs non-interactively so commands never hang awaiting credentials.
- Every action is journaled before and after execution.

## Local network transfer (`serve` / `pull`)

- `molt serve` exposes only the bundle and declared cache shares, read-only, strictly by indexed file entries.
- Each session generates an ephemeral TLS certificate. The pairing code encodes both the certificate fingerprint (verified by `pull` before sending credentials) and a 40-bit PIN.
- Rate limiting pauses the server for 60 seconds after 10 invalid PINs and terminates it after 50. Treat the pairing code as a temporary password and stop `molt serve` when finished.
- All transferred files are verified by SHA-256 before being moved into place. `molt pull` refuses destinations outside the home directory or inside sensitive directories (`.ssh`, `.gnupg`, `.aws`, `.kube`, `.config`).
- Local UDP discovery broadcasts only the host name and port—never the pairing code.

## Third-party plugins

- Executable plugins run with your user privileges during `scan`, `plan`, and `doctor`. Install only plugins you trust.
- Registry-installed plugins are pinned by SHA-256 in `plugins.lock`; modified files are skipped with a warning and never executed.
- Registry indexes are verified with Ed25519 signatures, and downloads are verified against index hashes. Installing an executable plugin or an unsigned source requires explicit confirmation (`--yes` non-interactively).
- Until the official signing key is published, installing from the official registry requires `--trust-key` or `--allow-unsigned`.

## Reporting a vulnerability

Report security issues privately via GitHub Security Advisories on this repository rather than opening a public issue. We aim to respond within 7 days.
