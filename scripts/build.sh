#!/bin/bash
# OpenClash for fnOS 构建脚本（在 Linux / WSL 中运行）
#
# 用法：
#   bash scripts/build.sh [--arch amd64|arm64] [--keep]
#
# 环境变量（可选）：
#   GO_BIN            指定 Go 工具链路径（默认自动查找 go）
#   FNPACK_BIN        指定 fnpack 路径（默认自动查找）
#   MIHOMO_VERSION    指定 mihomo 版本（默认 v1.19.36）
#   BUILD_ROOT        指定临时 staging 目录的父目录（默认 /tmp）
#
# 产出：
#   dist/openclash_<version>_<arch>.fpk（使用 fnpack 已导入的开发者证书签名）
#
# 依赖：
#   - Go 1.23+（纯 Go 静态编译，无需 CGO）
#   - fnpack（https://static2.fnnas.com/fnpack/fnpack-1.3.4-linux-amd64）
#   - fnOS 开发者证书（首次构建前执行：fnpack cert import -key ./developer.key -crt ./developer.crt）
#   - curl 或 wget、gzip（首次构建时下载 mihomo 内核到 vendor/cores 缓存）

set -euo pipefail

ARCH=""
KEEP=0
MIHOMO_VERSION="${MIHOMO_VERSION:-v1.19.36}"

usage() {
  sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --arch|-a)
      [ $# -ge 2 ] || { echo "错误：--arch 需要一个参数（amd64 或 arm64）"; exit 1; }
      ARCH="$2"
      shift 2
      ;;
    --arch=*)
      ARCH="${1#*=}"
      shift
      ;;
    --keep)
      KEEP=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "未知参数：$1"
      usage
      exit 1
      ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

if [ -z "$ARCH" ]; then
  case "$(uname -m)" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) echo "无法识别当前架构 $(uname -m)，请通过 --arch amd64|arm64 指定"; exit 1 ;;
  esac
fi

case "$ARCH" in
  amd64) PLATFORM="x86" ;;
  arm64) PLATFORM="arm" ;;
  *) echo "错误：不支持的架构 '$ARCH'（仅支持 amd64 或 arm64）"; exit 1 ;;
esac

# ---------- 查找工具链 ----------

find_go() {
  local candidate
  if [ -n "${GO_BIN:-}" ]; then
    if [ -x "$GO_BIN" ]; then echo "$GO_BIN"; return 0; fi
    candidate="$(command -v "$GO_BIN" 2>/dev/null || true)"
    if [ -n "$candidate" ]; then echo "$candidate"; return 0; fi
    echo "错误：GO_BIN=$GO_BIN 不可执行" >&2
    return 1
  fi
  for candidate in "$(command -v go 2>/dev/null || true)" /opt/ocbuild/tools/go/bin/go /usr/local/go/bin/go; do
    if [ -n "$candidate" ] && [ -x "$candidate" ] && "$candidate" version >/dev/null 2>&1; then
      echo "$candidate"
      return 0
    fi
  done
  echo "错误：未找到可用的 Go 工具链。请安装 Go 1.23+，或通过 GO_BIN=/path/to/go 指定。" >&2
  return 1
}

find_fnpack() {
  local candidate
  if [ -n "${FNPACK_BIN:-}" ]; then
    if [ -x "$FNPACK_BIN" ]; then echo "$FNPACK_BIN"; return 0; fi
    candidate="$(command -v "$FNPACK_BIN" 2>/dev/null || true)"
    if [ -n "$candidate" ]; then echo "$candidate"; return 0; fi
    echo "错误：FNPACK_BIN=$FNPACK_BIN 不可执行" >&2
    return 1
  fi
  for candidate in "$(command -v fnpack 2>/dev/null || true)" /usr/local/bin/fnpack /opt/ocbuild/dl/fnpack "$HOME/tools/fnpack"; do
    if [ -n "$candidate" ] && [ -x "$candidate" ]; then
      echo "$candidate"
      return 0
    fi
  done
  echo "错误：未找到 fnpack。请从 https://developer.fnnas.com/docs/cli/fnpack 下载 fnpack-1.3.4-linux-amd64 并放到 PATH，或通过 FNPACK_BIN 指定。" >&2
  return 1
}

GO_BIN="$(find_go)" || exit 1
FNPACK_BIN="$(find_fnpack)" || exit 1
echo "使用 Go:      $GO_BIN ($("$GO_BIN" version | cut -d' ' -f3))"
echo "使用 fnpack:  $FNPACK_BIN"

# ---------- 版本与目录 ----------

VERSION="$(grep -E '^version[[:space:]]*=' "$ROOT/manifest" | head -n1 | cut -d= -f2- | tr -d '[:space:]')"
APPNAME="$(grep -E '^appname[[:space:]]*=' "$ROOT/manifest" | head -n1 | cut -d= -f2- | tr -d '[:space:]')"
if [ -z "$VERSION" ] || [ -z "$APPNAME" ]; then
  echo "错误：无法从 manifest 读取 appname 或 version"
  exit 1
fi
echo "构建 $APPNAME v$VERSION（$ARCH / platform=$PLATFORM）"

BUILD_PARENT="${BUILD_ROOT:-/tmp}"
mkdir -p "$BUILD_PARENT"
STAGE="$(mktemp -d "$BUILD_PARENT/openclash-build-XXXXXX")"
cleanup() {
  if [ "$KEEP" -eq 1 ]; then
    echo "保留 staging 目录：$STAGE"
  else
    rm -rf "$STAGE"
  fi
}
trap cleanup EXIT

# ---------- 组装应用包 ----------

mkdir -p "$STAGE/app/server" "$STAGE/app/core" "$STAGE/app/ui" "$STAGE/cmd" "$STAGE/config" "$STAGE/wizard"
cp "$ROOT/manifest" "$ROOT/ICON.PNG" "$ROOT/ICON_256.PNG" "$STAGE/"
cp "$ROOT/LICENSE" "$STAGE/LICENSE"
sed -i "s/^platform[[:space:]]*=.*/platform=$PLATFORM/" "$STAGE/manifest"
cp -r "$ROOT/cmd/." "$STAGE/cmd/"
cp -r "$ROOT/config/." "$STAGE/config/"
cp -r "$ROOT/wizard/." "$STAGE/wizard/"
cp -r "$ROOT/app/ui/." "$STAGE/app/ui/"
cp -r "$ROOT/app/assets" "$STAGE/app/assets"
chmod 0755 "$STAGE"/cmd/* 2>/dev/null || true

# 清理可能混入的 macOS 元数据
find "$STAGE" -name '.DS_Store' -delete 2>/dev/null || true

# ---------- 编译 Go 后端（静态链接） ----------

echo "编译后端：linux/$ARCH ..."
(
  cd "$ROOT/src/server"
  CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" "$GO_BIN" build -trimpath \
    -ldflags "-s -w -X main.Version=$VERSION" \
    -o "$STAGE/app/server/openclash-server" .
)
chmod 0755 "$STAGE/app/server/openclash-server"

# ---------- 编译内置受限 root helper（opencode-helper） ----------

echo "编译 opencode-helper：linux/$ARCH ..."
(
  cd "$ROOT/src/server"
  CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" "$GO_BIN" build -trimpath \
    -ldflags "-s -w -X main.Version=$VERSION" \
    -o "$STAGE/app/server/opencode-helper" ./cmd/opencode-helper
)
chmod 0755 "$STAGE/app/server/opencode-helper"

# ---------- 获取 mihomo 内核 ----------

case "$ARCH" in
  amd64) CORE_FILE="mihomo-linux-amd64-compatible-${MIHOMO_VERSION}.gz" ;;
  arm64) CORE_FILE="mihomo-linux-arm64-${MIHOMO_VERSION}.gz" ;;
esac
CORE_CACHE_DIR="${CORE_CACHE_DIR:-$ROOT/vendor/cores}"
CORE_CACHE="$CORE_CACHE_DIR/$CORE_FILE"
if [ ! -s "$CORE_CACHE" ]; then
  mkdir -p "$CORE_CACHE_DIR"
  CORE_URL="https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/${CORE_FILE}"
  echo "下载 mihomo ${MIHOMO_VERSION}（$ARCH）：$CORE_URL"
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 20 -o "$CORE_CACHE.part" "$CORE_URL"
  elif command -v wget >/dev/null 2>&1; then
    wget -O "$CORE_CACHE.part" "$CORE_URL"
  else
    echo "错误：需要 curl 或 wget 下载 mihomo 内核"
    exit 1
  fi
  mv "$CORE_CACHE.part" "$CORE_CACHE"
fi
if ! gzip -t "$CORE_CACHE" 2>/dev/null; then
  echo "错误：mihomo 内核压缩包损坏：$CORE_CACHE（可删除该文件后重新构建）"
  exit 1
fi
gzip -dc "$CORE_CACHE" > "$STAGE/app/core/mihomo"
chmod 0755 "$STAGE/app/core/mihomo"
if [ "$(uname -m)" = "x86_64" ] && [ "$ARCH" = "amd64" ]; then
  echo "mihomo: $("$STAGE/app/core/mihomo" -v 2>/dev/null | head -n1)"
else
  echo "mihomo: 已内置 linux-$ARCH 内核（$(du -h "$STAGE/app/core/mihomo" | cut -f1)）"
fi

# ---------- 打包 ----------

echo "检查开发者证书 ..."
if ! "$FNPACK_BIN" cert status >/dev/null 2>&1; then
  echo "错误：未导入 fnOS 开发者证书，请先执行：fnpack cert import -key ./developer.key -crt ./developer.crt" >&2
  exit 1
fi

echo "调用 fnpack 证书签名打包 ..."
(
  cd "$STAGE"
  "$FNPACK_BIN" build >/dev/null
)
FPK_SRC="$STAGE/$APPNAME.fpk"
if [ ! -f "$FPK_SRC" ]; then
  FPK_SRC="$(find "$STAGE" -maxdepth 1 -name '*.fpk' | head -n1)"
fi
if [ -z "${FPK_SRC:-}" ] || [ ! -f "$FPK_SRC" ]; then
  echo "错误：fnpack 未生成 .fpk 文件"
  exit 1
fi

mkdir -p "$ROOT/dist"
OUT="$ROOT/dist/${APPNAME}_${VERSION}_${ARCH}.fpk"
cp "$FPK_SRC" "$OUT"
echo
echo "构建完成：$OUT（$(du -h "$OUT" | cut -f1)）"
echo "安装测试：appcenter-cli install-fpk \"$OUT\"（在飞牛 fnOS 设备上执行）"
