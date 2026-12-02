#!/usr/bin/env bash
# 跨平台编译并打包插件：dist/<id>/<version>/<os>_<arch>.zip
# 用法：./scripts/build.sh [id ...]   缺省构建全部 plugins/*
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIST="$ROOT/dist"
PLATFORMS=("linux/amd64" "linux/arm64" "darwin/amd64" "darwin/arm64")

json_version() { # $1 = plugin.json
  grep -o '"version"[[:space:]]*:[[:space:]]*"[^"]*"' "$1" | head -1 | sed -E 's/.*"([^"]*)"$/\1/'
}

build_one() {
  local dir="$1"; local id; id=$(basename "$dir")
  local manifest="$dir/plugin.json"
  [ -f "$manifest" ] || { echo "skip $id: no plugin.json"; return; }
  local version; version=$(json_version "$manifest")
  local out="$DIST/$id/$version"; mkdir -p "$out"
  for p in "${PLATFORMS[@]}"; do
    local os="${p%/*}" arch="${p#*/}"
    local stage; stage=$(mktemp -d)
    echo "  build $id $os/$arch"
    ( cd "$dir" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
        go build -trimpath -ldflags "-s -w" -o "$stage/$id" . )
    cp "$manifest" "$stage/plugin.json"
    ( cd "$stage" && zip -q -r "$out/${os}_${arch}.zip" "$id" plugin.json )
    rm -rf "$stage"
    echo "    sha256 $(shasum -a 256 "$out/${os}_${arch}.zip" | awk '{print $1}')  ${os}_${arch}.zip"
  done
}

if [ "$#" -gt 0 ]; then
  for id in "$@"; do build_one "$ROOT/plugins/$id"; done
else
  for dir in "$ROOT"/plugins/*/; do build_one "$dir"; done
fi
echo "done -> $DIST"
