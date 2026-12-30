#!/usr/bin/env python3
"""从 plugins/<id>/CHANGELOG.md 提取指定版本的小节，作为该插件 GitHub Release 的更新日志。

用法：python3 scripts/release-notes.py <plugin-id> <version>
成功时把 Markdown 正文输出到 stdout；找不到文件 / 版本小节 / 空内容时退出 1。
"""
from __future__ import annotations

import re
import sys
from pathlib import Path


def extract(plugin_id: str, version: str) -> str:
    path = Path("plugins") / plugin_id / "CHANGELOG.md"
    if not path.is_file():
        raise SystemExit(f"error: 缺少 {path}（每个插件必须维护自己的更新日志）")
    lines = path.read_text(encoding="utf-8").splitlines()
    wanted = f"## [{version}]"
    start = next((i for i, line in enumerate(lines) if line.startswith(wanted)), None)
    if start is None:
        raise SystemExit(f"error: {path} 里没有 {wanted} 小节（版本号必须与 plugin.json 一致）")
    end = next(
        (j for j in range(start + 1, len(lines)) if re.match(r"^## \[", lines[j])),
        len(lines),
    )
    body = "\n".join(lines[start + 1 : end]).strip()
    if not body:
        raise SystemExit(f"error: {path} 的 {wanted} 小节为空")
    return body + "\n"


def main() -> int:
    if len(sys.argv) != 3:
        raise SystemExit("usage: release-notes.py <plugin-id> <version>")
    sys.stdout.write(extract(sys.argv[1], sys.argv[2]))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
