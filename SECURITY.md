# Security

Molt reads a developer's machine and can install software, so its safety rules are part of the design, not an afterthought.

## What Molt reads

- Command output from package managers and tools (`winget export`, `npm ls`, `git config --global --list`).
- User environment variables and PATH from the registry (Windows).
- Configuration files it may capture (SSH config, shell profiles, VS Code settings).
- The first part of SSH private keys, only to check whether they have a passphrase. Key contents are never stored or sent anywhere.
- `.git/config` and `.git/HEAD` of repositories under the scanned folders.

## What Molt never does

- Store secret values. Captured files are scanned for credentials; a file that holds one is not copied, and only its location is recorded. Environment variables and Git settings that look like credentials are recorded by name only.
- Change the machine without a plan the user approved. `apply` asks first, and refuses to run without `--yes` when nobody is at a terminal.
- Let plugins change the machine. Plugins return proposed actions; only the core executes them.
- Send data anywhere. There is no telemetry and no account. Network access happens only through the package managers and `git clone` commands listed in the plan.

## Safety mechanisms

- Copies keep any different existing file as `<file>.molt-backup-<time>`.
- Bundle paths are validated so a manifest cannot write outside the bundle or read files outside it.
- Commands run with deadlines, and Git runs with prompts disabled so nothing waits silently for input.
- The journal records every action before and after it runs.

## Local network transfer

`molt serve` opens a port on your network until you stop it. It serves only the folders listed in the bundle, read only, and only files that appear in its own index, so a request cannot name any other path. The pairing code has two parts: a fingerprint of the session's certificate, which the other computer checks before sending anything, and a 40 bit PIN.

After ten wrong PINs the server pauses for a minute, and after fifty it stops. Treat the code like a password for the length of the transfer, and stop sharing afterwards. The transfer is encrypted, files are verified by SHA-256, and `molt pull` refuses to write outside your home folder or into folders that hold credentials. Shares are caches, never keys: the SSH plugin offers none.

The bundle is offered too and holds the same content the bundle always holds, with secrets already left out. While sharing, the computer answers a local broadcast with its name and port, which lets another computer find it but proves nothing; the code is never broadcast.

## Plugins from others

An executable plugin is a program and runs with your rights during scan, plan and doctor. Only install plugins you trust.

Plugins installed from a registry are pinned in `plugins.lock` by SHA-256 and loaded only while their file matches. Registry indexes are verified with Ed25519 signatures, and each download is checked against the hash in the index. Molt asks for approval before installing an executable plugin or anything from an unsigned source. The key list built into Molt is empty until the project publishes its first signing key, so until then installing from the official registry needs `--trust-key` or `--allow-unsigned`. Report a weakness in this chain privately, as described above.

## Reporting a vulnerability

Please report security issues privately through GitHub security advisories on this repository instead of a public issue. We aim to reply within 7 days.
