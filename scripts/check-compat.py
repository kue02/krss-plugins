#!/usr/bin/env python3
"""校验官方插件的兼容声明与发布前置资料。

规则：
- 宿主兼容窗口基线 SDKMinCompatibleVersion 必须等于已发布官方插件历史上
  实际声明过的最低 sdkVersion（当前是 0.1.3），不能提前抬高或随意降低；
- 每个插件 sdkVersion 必须落在 [SDKMinCompatibleVersion, SDKVersion]；
- 已发布版本的 sdkVersion / minHostVersion 不可修改；要改必须递增版本；
- 未发布的新插件 sdkVersion 跟随当前 SDKVersion；
- publish != false 的插件必须有 README.md、CHANGELOG.md（含当前版本节）和图标文件。

用法：
    python3 scripts/check-compat.py
    python3 scripts/check-compat.py --fix   # 只自动修复兼容声明字段
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PLUGINS_DIR = ROOT / "plugins"
VERSION_GO = ROOT / "sdk" / "plugin" / "version.go"

SEMVER_RE = re.compile(
    r"^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$"
)
PLUGIN_VERSION_RE = re.compile(r"^0\.0\.[1-9]$")


def git(*args: str) -> str:
    return subprocess.check_output(["git", *args], cwd=ROOT, text=True, stderr=subprocess.DEVNULL)


def parse_sdk_versions() -> tuple[str, str]:
    text = VERSION_GO.read_text(encoding="utf-8")
    m1 = re.search(r'SDKVersion\s*=\s*"([^"]+)"', text)
    m2 = re.search(r'SDKMinCompatibleVersion\s*=\s*"([^"]+)"', text)
    if not m1 or not m2:
        raise SystemExit("无法从 sdk/plugin/version.go 读取 SDKVersion / SDKMinCompatibleVersion")
    return m1.group(1), m2.group(1)


def semver_key(v: str) -> tuple[int, int, int, int, str]:
    """用于 0.x 兼容窗口比较；同号 prerelease 小于正式版。"""
    main, _, pre = v.partition("-")
    nums = [int(x) for x in main.split(".")]
    while len(nums) < 3:
        nums.append(0)
    return (nums[0], nums[1], nums[2], 0 if pre else 1, pre)


def validate_semver(value: object, field: str, errors: list[str], ctx: str) -> bool:
    if not isinstance(value, str) or not SEMVER_RE.fullmatch(value):
        errors.append(f"{ctx}: {field} 不是合法 SemVer: {value!r}")
        return False
    return True


def manifest_file(pid: str) -> Path:
    return PLUGINS_DIR / pid / "plugin.json"


def released_manifest(pid: str, version: str, tags: list[str]) -> tuple[str, dict] | None:
    candidates = [t for t in tags if t.startswith(pid + "/") or re.fullmatch(r"v0\.0\.\d+", t)]
    for tag in candidates:
        try:
            raw = git("show", f"{tag}:plugins/{pid}/plugin.json")
        except subprocess.CalledProcessError:
            continue
        try:
            data = json.loads(raw)
        except json.JSONDecodeError:
            continue
        if data.get("version") == version:
            return tag, data
    return None


def historical_sdk_versions(tags: list[str]) -> set[str]:
    versions: set[str] = set()
    for tag in tags:
        if not (re.fullmatch(r"v0\.0\.\d+", tag) or "/v" in tag):
            continue
        try:
            names = git("ls-tree", "-r", "--name-only", tag, "plugins").splitlines()
        except subprocess.CalledProcessError:
            continue
        for name in names:
            if not name.endswith("/plugin.json"):
                continue
            try:
                data = json.loads(git("show", f"{tag}:{name}"))
            except Exception:
                continue
            sdk = data.get("sdkVersion")
            if isinstance(sdk, str) and SEMVER_RE.fullmatch(sdk):
                versions.add(sdk)
    return versions


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--fix", action="store_true", help="自动修复已发布插件被误改的兼容声明；新插件补当前 sdkVersion")
    args = parser.parse_args()

    sdk_version, min_compatible = parse_sdk_versions()
    if not SEMVER_RE.fullmatch(sdk_version) or not SEMVER_RE.fullmatch(min_compatible):
        print(f"SDK 常量版本号非法: SDKVersion={sdk_version!r}, SDKMinCompatibleVersion={min_compatible!r}", file=sys.stderr)
        return 1
    if semver_key(sdk_version) < semver_key(min_compatible):
        print(f"SDKVersion {sdk_version} 低于 SDKMinCompatibleVersion {min_compatible}", file=sys.stderr)
        return 1

    try:
        tags = git("tag", "--list").splitlines()
    except subprocess.CalledProcessError as exc:
        print(f"读取 git tag 失败（CI 需要 fetch-depth: 0）: {exc}", file=sys.stderr)
        return 1
    if not tags:
        print("没有读取到 git tag（CI 需要 fetch-depth: 0）", file=sys.stderr)
        return 1

    errors: list[str] = []
    warnings: list[str] = []
    fixed = 0

    historical = historical_sdk_versions(tags)
    if historical:
        min_hist = min(historical, key=semver_key)
        if semver_key(min_compatible) != semver_key(min_hist):
            errors.append(
                f"SDKMinCompatibleVersion={min_compatible} 与已发布插件历史最低 sdkVersion={min_hist} 不一致；"
                "兼容窗口基线必须保持等于历史最低值，不能提前抬高"
            )
    else:
        warnings.append("未在 git tag 中找到历史插件清单，跳过兼容窗口基线历史比对")

    manifests: dict[str, dict] = {}
    paths: dict[str, Path] = {}
    for path in sorted(PLUGINS_DIR.glob("*/plugin.json")):
        pid = path.parent.name
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError as exc:
            errors.append(f"{path.relative_to(ROOT)}: JSON 解析失败: {exc}")
            continue
        manifests[pid] = data
        paths[pid] = path

    for pid, data in sorted(manifests.items()):
        ctx = f"plugins/{pid}/plugin.json"
        version = data.get("version", "")
        if not isinstance(version, str) or not PLUGIN_VERSION_RE.fullmatch(version):
            errors.append(f"{ctx}: version={version!r} 必须符合 0.0.1 → 0.0.9 的插件版本规则")

        sdk_ok = validate_semver(data.get("sdkVersion"), "sdkVersion", errors, ctx)
        host_ok = validate_semver(data.get("minHostVersion"), "minHostVersion", errors, ctx)
        if sdk_ok:
            sdk = data["sdkVersion"]
            if semver_key(sdk) < semver_key(min_compatible) or semver_key(sdk) > semver_key(sdk_version):
                errors.append(
                    f"{ctx}: sdkVersion={sdk} 超出宿主兼容窗口 [{min_compatible}, {sdk_version}]"
                )

        released = released_manifest(pid, version, tags) if isinstance(version, str) else None
        if released:
            tag, old = released
            changed = False
            for field in ("sdkVersion", "minHostVersion"):
                if data.get(field) != old.get(field):
                    msg = (
                        f"{ctx}: 已发布版本 {version}（tag {tag}）的 {field} 为 {old.get(field)!r}，"
                        f"当前被改成 {data.get(field)!r}；已发布声明不可变，要改请递增版本"
                    )
                    if args.fix and old.get(field) is not None:
                        data[field] = old.get(field)
                        changed = True
                        fixed += 1
                    else:
                        errors.append(msg)
            if changed:
                paths[pid].write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        else:
            # 未发布的新插件/当前未发布版本：sdkVersion 跟随当前 SDK
            if sdk_ok and data.get("sdkVersion") != sdk_version:
                msg = f"{ctx}: 未发布插件 sdkVersion={data.get('sdkVersion')!r} 应为当前 SDKVersion={sdk_version!r}"
                if args.fix:
                    data["sdkVersion"] = sdk_version
                    paths[pid].write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
                    fixed += 1
                else:
                    errors.append(msg)

        if data.get("publish") is False:
            continue
        plugin_dir = PLUGINS_DIR / pid
        readme = plugin_dir / "README.md"
        if not readme.is_file() or not readme.read_text(encoding="utf-8").strip():
            errors.append(f"{ctx}: publish=true 的插件缺少 README.md")
        changelog = plugin_dir / "CHANGELOG.md"
        if not changelog.is_file():
            errors.append(f"{ctx}: publish=true 的插件缺少 CHANGELOG.md")
        elif isinstance(version, str) and f"## [{version}]" not in changelog.read_text(encoding="utf-8"):
            errors.append(f"{ctx}: CHANGELOG.md 缺少当前版本节 ## [{version}]")
        icon = data.get("icon")
        if not isinstance(icon, str) or not icon or not (plugin_dir / icon).is_file():
            errors.append(f"{ctx}: icon 指向的包内文件不存在: {icon!r}")

    for w in warnings:
        print(f"WARN: {w}")
    if fixed:
        print(f"已自动修复 {fixed} 处兼容声明字段（--fix）")
    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        print(f"\n兼容声明检查失败：{len(errors)} 项。可先运行 python3 scripts/check-compat.py --fix 修复可自动项。", file=sys.stderr)
        return 1

    print(
        f"兼容声明检查通过：SDKVersion={sdk_version}，SDKMinCompatibleVersion={min_compatible}，"
        f"{len(manifests)} 个插件清单"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
