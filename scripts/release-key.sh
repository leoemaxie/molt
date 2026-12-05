#!/usr/bin/env bash
# Create the official Molt registry signing key, make Molt trust it, sign
# registry/, and optionally publish the signed registry.
#
#   scripts/release-key.sh             # make the key, trust it, sign registry/
#   scripts/release-key.sh --publish   # same, then push to leoemaxie/molt-registry
#
# Runs in Git Bash on Windows, and on Linux and macOS. Needs Go and git; the
# --publish step needs push access to the registry repository.
#
# The private key never enters the repository. It is written to
# $MOLT_KEY_DIR (default ~/.molt-keys, readable only by you). Back it up
# offline (a password manager or an encrypted USB drive) before you rely on
# it: whoever holds it can sign plugins every Molt install trusts, and
# without it you cannot sign registry updates. Run the script again to
# re-sign after "make registry"; it reuses the existing key.

set -euo pipefail

NAME="${MOLT_KEY_NAME:-molt-official-$(date +%Y)}"
KEY_DIR="${MOLT_KEY_DIR:-$HOME/.molt-keys}"
REGISTRY_REPO="${MOLT_REGISTRY_REPO:-https://github.com/leoemaxie/molt-registry.git}"
PUBLISH=0

for arg in "$@"; do
  case "$arg" in
    --publish) PUBLISH=1 ;;
    -h|--help) sed -n '2,17p' "$0"; exit 0 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

MOLT="$WORK/molt"
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) MOLT="$MOLT.exe" ;; esac

echo "Building molt"
go build -o "$MOLT" ./cmd/molt

mkdir -p "$KEY_DIR"
chmod 700 "$KEY_DIR" 2>/dev/null || true

PRIV="$KEY_DIR/$NAME.key"
PUB="$KEY_DIR/$NAME.pub"

if [[ -f "$PRIV" && -f "$PUB" ]]; then
  echo "Reusing the key in $KEY_DIR ($NAME)"
else
  echo "Creating signing key $NAME in $KEY_DIR"
  (cd "$KEY_DIR" && "$MOLT" registry keygen "$NAME")
  chmod 600 "$PRIV" 2>/dev/null || true

  # chmod does not restrict access on Windows; remove inherited access and
  # leave the file readable by the current user only.
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*) icacls "$(cygpath -w "$PRIV")" /inheritance:r /grant:r "${USERNAME}:F" >/dev/null ;;
  esac
fi

PUBLINE="$(tr -d '\r' < "$PUB")"

# Molt trusts the keys in internal/trust/official.keys out of the box.
if grep -qxF "$PUBLINE" internal/trust/official.keys; then
  echo "internal/trust/official.keys already trusts this key"
else
  printf '%s\n' "$PUBLINE" >> internal/trust/official.keys
  echo "Added the public key to internal/trust/official.keys"
fi

echo "Building and signing registry/"
"$MOLT" registry build plugins -out registry -name molt-official
"$MOLT" registry sign registry -key "$PRIV"
"$MOLT" registry check registry

# Verify the way a user's Molt will: only this public key is trusted.
if ! "$MOLT" plugins search --registry ./registry --trust-key "$PUB" --json | grep -q '"signed_by"'; then
  echo "The signed registry did not verify with $PUB" >&2
  exit 1
fi

echo "Signature verifies with $PUB"

go test ./internal/trust ./internal/registry

if [[ "$PUBLISH" == 1 ]]; then
  echo "Publishing to $REGISTRY_REPO"
  git clone --quiet --depth 1 "$REGISTRY_REPO" "$WORK/registry-repo"
  rm -rf "$WORK/registry-repo/plugins"
  cp -R registry/plugins "$WORK/registry-repo/plugins"
  cp registry/index.json registry/index.json.sig "$WORK/registry-repo/"
  cp "$PUB" "$WORK/registry-repo/molt-official.pub"

  (
    cd "$WORK/registry-repo"
    git add -A
    if git diff --cached --quiet; then
      echo "molt-registry is already up to date"
    else
      git commit --quiet -m "Sign the registry with $NAME"
      git push --quiet
      echo "Pushed the signed registry"
    fi
  )
fi

cat <<EOF

Done. Key id and files:
  private  $PRIV   (secret: back it up offline now)
  public   $PUB

Next:
  1. Commit internal/trust/official.keys and registry/ in this repository,
     so the next Molt release trusts the key and ships the signature.
EOF

if [[ "$PUBLISH" == 0 ]]; then
  echo "  2. Publish: scripts/release-key.sh --publish"
fi
