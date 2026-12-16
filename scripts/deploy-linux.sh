#!/usr/bin/env bash
# Build OwO! Host from this checkout, install or update it as systemd services, then check it and
# offer to repair what is wrong. Safe to run again: settings, passwords and data are kept, and an
# OwO! VM installation is moved over first. Run as your own user; it asks for sudo when needed.
#   scripts/deploy-linux.sh [owohostctl install options]
#   first time, for example: scripts/deploy-linux.sh -vm-dir /srv/vms
set -Eeuo pipefail
cd "$(dirname "$0")/.."

fail() { echo "$*" >&2; exit 1; }
[[ $(uname -s) == Linux ]] || fail "只支持 Linux。Windows 请用发布包里的 owohostctl install。"
[[ $EUID -ne 0 ]] || fail "请用普通用户运行，需要 root 的步骤会自己调用 sudo。"
command -v systemctl >/dev/null || fail "需要 systemd。"
command -v vmrest >/dev/null || fail "找不到 vmrest，请先安装 VMware Workstation。"
for tool in go npm git sudo; do
  command -v "$tool" >/dev/null || fail "缺少 $tool，请先安装。"
done

# A build between releases reports the last release plus the commit: the panel then offers the
# next signed release, never an older one.
version="$(git describe --tags --abbrev=0)+$(git rev-parse --short HEAD)"
[[ -z $(git status --porcelain) ]] || version+=".dirty"
out=bin/deploy

echo "==> 构建网页"
npm --prefix web ci --no-audit --no-fund
npm --prefix web run build
echo "==> 构建 $version"
mkdir -p "$out"
go build -trimpath -ldflags "-X owohost/internal/update.Version=$version" -o "$out/owohost" ./cmd/owohost
go build -trimpath -ldflags "-X main.version=$version" -o "$out/owohostctl" ./cmd/owohostctl

echo "==> 安装（需要 sudo 密码）"
sudo "$out/owohostctl" install -source vmware -binary "$PWD/$out/owohost" "$@"
echo "==> 体检"
sudo /usr/local/bin/owohostctl doctor
