#!/usr/bin/env bash
# 解析 per-plugin 发版标签：<plugin-id>/v<semver>（如 bark/v0.0.2）。
# 用法：parse-release-tag.sh <tag>
# 成功输出一行 "<plugin-id> <version>"；格式非法退出 1。
set -euo pipefail

tag="${1:?usage: parse-release-tag.sh <tag>}"
if [[ "$tag" =~ ^([^/]+)/v([0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?)$ ]]; then
  echo "${BASH_REMATCH[1]} ${BASH_REMATCH[2]}"
  exit 0
fi

echo "invalid release tag: '$tag'（期望 <plugin-id>/v<semver>，如 bark/v0.0.2）" >&2
exit 1
