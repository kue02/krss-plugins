#!/usr/bin/env bash
# 本地校验 registry.json 与仓库源码 / 构建产物一致。
# 用法：
#   check-registry.sh              # 校验元数据与平台地址（CI 默认口径，跨工具链友好）
#   check-registry.sh --check-hashes # 额外比对每个平台包的 sha256/size（需按相同工具链重建）
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

if [[ "${1:-}" == "--check-hashes" ]]; then
  exec python3 scripts/gen-registry.py --check --check-hashes
fi
exec python3 scripts/gen-registry.py --check
