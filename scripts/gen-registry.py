#!/usr/bin/env python3
"""从 plugins/*/plugin.json + dist/ 里的构建产物生成 registry.json。

商店（Krss 插件页）只读 registry.json；这个脚本让「仓库里有哪些插件」自动变成
商店清单，不再手工维护：新增插件只要放进 plugins/<id>/ 并打 tag 发版，CI 会重建
registry.json。本地用法：

    python3 scripts/gen-registry.py            # 生成 registry.json
    python3 scripts/gen-registry.py --check    # 只校验 registry.json 是否最新

平台包地址默认指向 GitHub Release 的 v<version> tag；可用 --base-url 覆盖
（例如本地测试：--base-url http://127.0.0.1:18091）。
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PLUGINS_DIR = ROOT / "plugins"
DIST_DIR = ROOT / "dist"
REGISTRY = ROOT / "registry.json"
DEFAULT_REPO = os.environ.get("GITHUB_REPOSITORY", "kue02/krss-plugins")

# 本批插件构建所用的 SDK 版本。plugin.json 没写 sdkVersion 时回落这个默认值；
# minHostVersion 不设默认：插件不声明就表示不限制宿主版本（缺省 = 旧口径放行）。
DEFAULT_SDK_VERSION = "0.1.0"


def sha256_of(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def platform_of(filename: str) -> str | None:
    """从 <id>-<version>-<os>_<arch>.zip 里取 <os>-<arch>。"""
    stem = filename[:-4] if filename.endswith(".zip") else filename
    parts = stem.split("-")
    if len(parts) < 2:
        return None
    os_part, _, arch = parts[-1].partition("_")
    if not os_part or not arch:
        return None
    return f"{os_part}-{arch}"


def collect(base_url: str | None, repo: str) -> dict:
    plugins = []
    for manifest_path in sorted(PLUGINS_DIR.glob("*/plugin.json")):
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        if manifest.get("publish") is False:
            continue
        pid = manifest.get("id") or manifest_path.parent.name
        version = manifest.get("version") or "0.0.0"
        platforms: dict[str, dict] = {}
        out_dir = DIST_DIR / pid / version
        if out_dir.is_dir():
            for zip_path in sorted(out_dir.glob("*.zip")):
                key = platform_of(zip_path.name)
                if not key:
                    continue
                if base_url:
                    url = f"{base_url.rstrip('/')}/{zip_path.name}"
                else:
                    url = f"https://github.com/{repo}/releases/download/v{version}/{zip_path.name}"
                platforms[key] = {
                    "url": url,
                    "sha256": sha256_of(zip_path),
                    "size": zip_path.stat().st_size,
                }
        item = {
            "id": pid,
            "name": manifest.get("name") or pid,
            "description": manifest.get("description", ""),
            "version": version,
            "author": manifest.get("author", "Krss"),
            "tier": manifest.get("tier", "official"),
            "platforms": platforms,
        }
        if manifest.get("icon"):
            item["icon"] = manifest["icon"]
        # 安装确认弹窗用：插件声明的能力与代抓主机（最终仍以包内 manifest 为准）。
        if manifest.get("permissions"):
            item["permissions"] = manifest["permissions"]
        if manifest.get("network"):
            item["network"] = manifest["network"]
        if manifest.get("credentialSites"):
            item["credentialSites"] = manifest["credentialSites"]
        # 兼容声明：sdkVersion 缺省回落本批默认 SDK 版本；minHostVersion 缺省不写（不限制宿主版本）。
        item["sdkVersion"] = manifest.get("sdkVersion") or DEFAULT_SDK_VERSION
        if manifest.get("minHostVersion"):
            item["minHostVersion"] = manifest["minHostVersion"]
        # 详情面板用：插件主页 + README 地址。清单只放地址不放全文，
        # 点「查看详情」时由 Krss 后端按需拉取并缓存（README 几千字也不占清单）。
        item["homepage"] = manifest.get("homepage") or (
            f"https://github.com/{repo}/tree/main/plugins/{pid}"
        )
        if (manifest_path.parent / "README.md").is_file():
            item["readmeUrl"] = manifest.get("readmeUrl") or (
                f"https://raw.githubusercontent.com/{repo}/main/plugins/{pid}/README.md"
            )
        plugins.append(item)
    return {
        "version": 1,
        "generatedAt": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "plugins": plugins,
    }


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--base-url", default=None, help="覆盖平台包下载地址前缀")
    parser.add_argument("--repo", default=DEFAULT_REPO, help="owner/repo，用于拼 Release 地址")
    parser.add_argument("--check", action="store_true", help="只校验 registry.json 是否最新")
    args = parser.parse_args()

    data = collect(args.base_url, args.repo)
    text = json.dumps(data, ensure_ascii=False, indent=2) + "\n"

    if args.check:
        if not REGISTRY.exists():
            print("registry.json 不存在", file=sys.stderr)
            return 1
        current = json.loads(REGISTRY.read_text(encoding="utf-8"))
        current.pop("generatedAt", None)
        fresh = json.loads(text)
        fresh.pop("generatedAt", None)
        if current != fresh:
            print("registry.json 与仓库内容不一致，请运行 scripts/gen-registry.py", file=sys.stderr)
            return 1
        print("registry.json OK")
        return 0

    REGISTRY.write_text(text, encoding="utf-8")
    print(f"registry.json: {len(data['plugins'])} 个插件")
    for item in data["plugins"]:
        print(f"  - {item['id']} {item['version']} platforms={sorted(item['platforms'])}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
