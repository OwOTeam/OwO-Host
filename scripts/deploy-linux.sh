#!/usr/bin/env bash
# Build OwO! Host from this checkout, install or update it as systemd services, then check it and
# offer to repair what is wrong. Safe to run again: settings, passwords and data are kept, and an
# OwO! VM installation is moved over first. Run as your own user; it asks for sudo when needed.
#   scripts/deploy-linux.sh [owohostctl install options]
#   first time, for example: scripts/deploy-linux.sh -vm-dir /srv/vms
set -Eeuo pipefail
cd "$(dirname "$0")/.."

fail() { echo "$*" >&2; exit 1; }
[[ $(uname -s) == Linux ]] || fail "Linux only. On Windows use owohostctl install from the release package."
[[ $EUID -ne 0 ]] || fail "Run as a regular user; steps that need root call sudo themselves."
command -v systemctl >/dev/null || fail "systemd is required."
command -v vmrest >/dev/null || fail "vmrest not found; install VMware Workstation first."
for tool in go npm git sudo; do
  command -v "$tool" >/dev/null || fail "$tool is missing; install it first."
done

# A build between releases reports the last release plus the commit: the panel then offers the
# next signed release, never an older one.
version="$(git describe --tags --abbrev=0)+$(git rev-parse --short HEAD)"
[[ -z $(git status --porcelain) ]] || version+=".dirty"
out=bin/deploy

echo "==> Building the web pages"
npm --prefix web ci --no-audit --no-fund
npm --prefix web run build
echo "==> Building $version"
mkdir -p "$out"
go build -trimpath -ldflags "-X owohost/internal/update.Version=$version" -o "$out/owohost" ./cmd/owohost
go build -trimpath -ldflags "-X main.version=$version" -o "$out/owohostctl" ./cmd/owohostctl

echo "==> Installing (needs your sudo password)"
sudo "$out/owohostctl" install -source vmware -binary "$PWD/$out/owohost" "$@"
echo "==> Health check"
sudo /usr/local/bin/owohostctl doctor
