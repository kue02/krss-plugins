#!/usr/bin/env bash
# 跨平台编译并打包插件：dist/<id>/<version>/<os>_<arch>.zip
# 用法：./scripts/build.sh [id ...]   缺省构建全部 plugins/*
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIST="$ROOT/dist"
PLATFORMS=("linux/amd64" "linux/arm64" "darwin/amd64" "darwin/arm64")

json_version() { # $1 = plugin.json（顶层字段）
  manifest_field "$1" version
}

manifest_field() { # $1 = plugin.json，$2 = 顶层字段名；用 python 解析，避免被清单内嵌套项的同名键抢先
  python3 -c 'import json,sys; m=json.load(open(sys.argv[1])); print(m.get(sys.argv[2]) or "")' "$1" "$2"
}

build_one() {
  local dir="$1"; local id; id=$(basename "$dir")
  local manifest="$dir/plugin.json"
  [ -f "$manifest" ] || { echo "error: $id 缺少 plugin.json" >&2; exit 1; }
  local version; version=$(json_version "$manifest")
  echo "== build $id $version"
  local out="$DIST/$id/$version"; mkdir -p "$out"
  for p in "${PLATFORMS[@]}"; do
    local os="${p%/*}" arch="${p#*/}"
    local stage; stage=$(mktemp -d)
    echo "  build $id $os/$arch"
    ( cd "$dir" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
        go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$stage/$id" . )
    cp "$manifest" "$stage/plugin.json"
    # 插件图标是插件包内资源：manifest 的 icon 写相对文件路径，打包时一并带上。
    local icon; icon=$(manifest_field "$manifest" icon)
    local zip_entries=("$id" plugin.json)
    if [ -n "$icon" ] && [ -f "$dir/$icon" ]; then
      mkdir -p "$stage/$(dirname "$icon")"
      cp "$dir/$icon" "$stage/$icon"
      touch -t 200001010000 "$stage/$icon"
      zip_entries+=("$icon")
    fi
    # 固定 mtime，让同样的源码产出同样的 zip（registry 里的 sha256 才能稳定）
    touch -t 200001010000 "$stage/$id" "$stage/plugin.json"
    ( cd "$stage" && TZ=UTC zip -q -X -r "$out/${id}-${version}-${os}_${arch}.zip" "${zip_entries[@]}" )
    rm -rf "$stage"
    echo "    sha256 $(shasum -a 256 "$out/${id}-${version}-${os}_${arch}.zip" | awk '{print $1}')  ${id}-${version}-${os}_${arch}.zip"
  done
}

if [ "$#" -gt 0 ]; then
  for id in "$@"; do build_one "$ROOT/plugins/$id"; done
else
  for dir in "$ROOT"/plugins/*/; do build_one "$dir"; done
fi
echo "done -> $DIST"
