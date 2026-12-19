#!/usr/bin/env bash
# Bray 安装脚本
#
# 用法：
#   curl -fsSL https://raw.githubusercontent.com/DXHM/bray/main/install.sh | bash
#
# 可选变量：
#   BRAY_VERSION=v0.1.0        指定版本（默认 latest）
#   BRAY_PREFIX=$HOME/.local/bin  安装目录（默认 /usr/local/bin）
#   BRAY_REPO=DXHM/bray         仓库名
set -euo pipefail

REPO="${BRAY_REPO:-DXHM/bray}"
VERSION="${BRAY_VERSION:-}"
PREFIX="${BRAY_PREFIX:-/usr/local/bin}"

info() { printf '  \033[36m›\033[0m %s\n' "$*"; }
ok()   { printf '  \033[32m✓\033[0m %s\n' "$*"; }
warn() { printf '  \033[33m!\033[0m %s\n' "$*"; }
die()  { printf '  \033[31m✗\033[0m %s\n' "$*" >&2; exit 1; }

need() { command -v "$1" >/dev/null 2>&1 || die "缺少依赖：$1"; }

need curl
need tar

case "$(uname -s)" in
  Linux)  OS=linux ;;
  Darwin) OS=darwin ;;
  *) die "不支持的系统：$(uname -s)（本脚本只负责 Linux/macOS，Windows 请用 WSL）" ;;
esac

case "$(uname -m)" in
  x86_64|amd64)   ARCH=amd64 ;;
  aarch64|arm64)  ARCH=arm64 ;;
  i386|i686)      ARCH=386 ;;
  armv7l|armv7)   ARCH=armv7 ;;
  *) die "不支持的架构：$(uname -m)" ;;
esac

if [ -z "$VERSION" ]; then
  info "查询最新版本…"
  # 优先读 releases/latest 的 302 跳转取 tag，可绕过 GitHub API 的匿名限流
  VERSION="$(curl -fsSLI -o /dev/null -w '%{url_effective}' \
    "https://github.com/$REPO/releases/latest" 2>/dev/null \
    | sed -nE 's#.*/tag/([^/]+)$#\1#p')"
  if [ -z "$VERSION" ]; then
    VERSION="$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" \
      | grep -m1 '"tag_name"' \
      | sed -E 's/.*"tag_name": *"([^"]+)".*/\1/')"
  fi
  [ -n "$VERSION" ] || die "获取最新版本失败，可指定：BRAY_VERSION=v0.1.1"
fi

BASE="${VERSION#v}"
FILE="bray_${BASE}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/$REPO/releases/download/${VERSION}/${FILE}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

info "下载 $URL"
curl -fL --progress-bar "$URL" -o "$TMP/$FILE" || die "下载失败，检查网络或版本号是否存在"
tar -xzf "$TMP/$FILE" -C "$TMP" || die "解压失败（文件可能不完整）"
[ -f "$TMP/bray" ] || die "压缩包里没有 bray 可执行文件"

install -d "$PREFIX" 2>/dev/null || true
if install -m755 "$TMP/bray" "$PREFIX/bray" 2>/dev/null; then
  ok "已安装到 $PREFIX/bray"
else
  warn "$PREFIX 不可写，尝试 sudo"
  sudo install -d "$PREFIX"
  sudo install -m755 "$TMP/bray" "$PREFIX/bray"
  ok "已安装到 $PREFIX/bray"
fi

if ! command -v bray >/dev/null 2>&1; then
  warn "$PREFIX 不在 PATH 中，请把它加入 PATH"
fi

ok "安装完成"
echo
echo "  下一步："
echo "    bray doctor          # 环境自检"
echo "    bray core install    # 下载 mihomo 内核"
echo "    bray import \"vless://...\""
echo "    bray on && bray curl -I https://www.google.com"
