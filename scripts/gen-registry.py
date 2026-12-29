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
import subprocess
import copy
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PLUGINS_DIR = ROOT / "plugins"
DIST_DIR = ROOT / "dist"
REGISTRY = ROOT / "registry.json"
DEFAULT_REPO = os.environ.get("GITHUB_REPOSITORY", "kue02/krss-plugins")
SIGNING_KEY_ENV = "KRSS_PLUGIN_SIGNING_PRIVATE_KEY"
SIGNING_KEY_ID_ENV = "KRSS_PLUGIN_SIGNING_KEY_ID"
DEFAULT_SIGNING_KEY_ID = "official-2026-12"

# 本批插件构建所用的 SDK 版本。plugin.json 没写 sdkVersion 时回落这个默认值；
# minHostVersion 不设默认：插件不声明就表示不限制宿主版本（缺省 = 旧口径放行）。
DEFAULT_SDK_VERSION = "0.1.7"

# per-plugin 发版标签形如 <plugin-id>/v<version>，Release 资产下载地址同样按插件分目录。
# 标签里的斜杠在下载 URL 中按字面路径分段保留（不做 %2F 编码），GitHub 按完整标签名解析。
def release_download_url(repo: str, plugin_id: str, version: str, artifact: str) -> str:
    return f"https://github.com/{repo}/releases/download/{plugin_id}/v{version}/{artifact}"


def icon_url_for(repo: str, plugin_id: str, icon: str) -> str:
    """清单图标对应的可访问 URL。

    icon 为外部 https URL 时原样返回；为包内相对路径时指向 main 分支上的仓库原始文件，
    供宿主发现页在未安装时拉取/缓存图标。
    """
    if icon.startswith("http://") or icon.startswith("https://"):
        return icon
    return f"https://raw.githubusercontent.com/{repo}/main/plugins/{plugin_id}/{icon}"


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


def signature_canonical(plugin_id: str, version: str, platform_key: str, sha256_hex: str) -> str:
    """与宿主 plugin_signature.go 的 signatureCanonical 完全一致。"""
    return f"krss-plugin/v1\nplugin={plugin_id}\nversion={version}\nplatform={platform_key}\nsha256={sha256_hex}\n"


def sign_messages(messages: list[str]) -> list[str]:
    key = os.environ.get(SIGNING_KEY_ENV, "").strip()
    if not key:
        raise SystemExit(f"error: --sign 需要环境变量 {SIGNING_KEY_ENV}（只从 GitHub Secrets 注入）")
    proc = subprocess.run(
        ["go", "run", str(ROOT / "scripts" / "sign_ed25519.go")],
        input=__import__("json").dumps(messages),
        text=True,
        capture_output=True,
        cwd=str(ROOT),
    )
    if proc.returncode != 0:
        raise SystemExit("error: 签名失败: " + proc.stderr.strip()[:500])
    return __import__("json").loads(proc.stdout)


def append_signatures(data: dict) -> None:
    key_id = os.environ.get(SIGNING_KEY_ID_ENV, "").strip() or DEFAULT_SIGNING_KEY_ID
    targets = []
    messages = []
    for item in data["plugins"]:
        for platform_key, platform in item.get("platforms", {}).items():
            targets.append((platform, key_id))
            messages.append(signature_canonical(item["id"], item["version"], platform_key, platform["sha256"]))
    if not messages:
        return
    sigs = sign_messages(messages)
    if len(sigs) != len(targets):
        raise SystemExit("error: 签名数量与平台包数量不一致")
    for (platform, key_id), sig in zip(targets, sigs):
        platform["signature"] = {"alg": "ed25519", "keyId": key_id, "signature": sig}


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
                    url = release_download_url(repo, pid, version, zip_path.name)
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
            item["iconUrl"] = icon_url_for(repo, pid, manifest["icon"])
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


def preserve_published_platforms(data: dict) -> None:
    """同一插件版本沿用已发布登记的包哈希。

    registry.json 里同一版本号的下载 URL 指向不可变的旧 Release；只要版本没变，
    即便当前仓库重新构建出的 zip 字节不同（例如内置 SDK 源副本更新、工具链补丁变化），
    商店也必须继续使用旧 Release 资产的 sha256/size/签名，避免安装时报哈希不匹配。
    版本号 bump 后 URL 变化，才会使用本次构建的新包并重新签名。
    """
    if not REGISTRY.exists():
        return
    try:
        prev = json.loads(REGISTRY.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return
    prev_by_id = {item.get("id"): item for item in prev.get("plugins", [])}
    for item in data.get("plugins", []):
        old = prev_by_id.get(item.get("id"))
        if not old or old.get("version") != item.get("version"):
            continue
        old_platforms = old.get("platforms") or {}
        platforms = item.get("platforms") or {}
        for key, platform in platforms.items():
            old_platform = old_platforms.get(key)
            if (
                old_platform
                and old_platform.get("url") == platform.get("url")
                and old_platform.get("sha256")
            ):
                platforms[key] = copy.deepcopy(old_platform)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--base-url", default=None, help="覆盖平台包下载地址前缀")
    parser.add_argument("--repo", default=DEFAULT_REPO, help="owner/repo，用于拼 Release 地址")
    parser.add_argument("--check", action="store_true", help="只校验 registry.json 与源码/构建产物的元数据与平台地址一致（默认忽略二进制 sha/size 与签名，跨 Go 工具链友好）")
    parser.add_argument("--check-hashes", action="store_true", help="与 --check 同用，额外比对每个平台包的 sha256/size（要求用与发布相同的 Go 工具链重新构建）")
    parser.add_argument("--sign", action="store_true", help="用环境变量 KRSS_PLUGIN_SIGNING_PRIVATE_KEY 为每个平台包写 Ed25519 签名（发布流水线专用）")
    parser.add_argument("--no-preserve", action="store_true", help="不要沿用旧登记的包哈希/签名（本地全量重建 dist 后使用；默认同一版本沿用已发布 Release 资产）")
    args = parser.parse_args()

    data = collect(args.base_url, args.repo)
    if not args.no_preserve:
        preserve_published_platforms(data)
    if args.sign:
        append_signatures(data)
    text = json.dumps(data, ensure_ascii=False, indent=2) + "\n"

    if args.check:
        if not REGISTRY.exists():
            print("registry.json 不存在", file=sys.stderr)
            return 1
        def normalize(d: dict) -> dict:
            out = copy.deepcopy(d)
            out.pop("generatedAt", None)
            for item in out.get("plugins", []):
                for platform in item.get("platforms", {}).values():
                    platform.pop("signature", None)
                    if not args.check_hashes:
                        platform.pop("sha256", None)
                        platform.pop("size", None)
            return out
        current = normalize(json.loads(REGISTRY.read_text(encoding="utf-8")))
        fresh = normalize(json.loads(text))
        if current != fresh:
            print("registry.json 与仓库内容不一致，请运行 scripts/gen-registry.py", file=sys.stderr)
            return 1
        print("registry.json OK" + ("（含哈希）" if args.check_hashes else "（元数据/平台地址）"))
        return 0

    REGISTRY.write_text(text, encoding="utf-8")
    print(f"registry.json: {len(data['plugins'])} 个插件")
    for item in data["plugins"]:
        print(f"  - {item['id']} {item['version']} platforms={sorted(item['platforms'])}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
