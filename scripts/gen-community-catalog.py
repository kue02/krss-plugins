#!/usr/bin/env python3
"""生成 Krss 社区插件轻量发现目录（dist 分支 community.json）。

由 GitHub Actions 定时执行：使用 GITHUB_TOKEN 调一次 GitHub Search API 扫描
topic:krss-plugin 仓库，再并发读取各仓库默认分支根目录的 registry.json / bundle.json，
只输出发现与展示所需字段（不含平台下载地址、sha256、签名和 README 正文）。

某个仓库读取失败时保留上一版目录里该仓库的条目；缺失字段不补造。
输出稳定排序的紧凑 JSON，方便 CDN/raw 分发和客户端本地缓存。
"""
from __future__ import annotations

import argparse
import concurrent.futures
import datetime as dt
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import Any

DEFAULT_TOPIC = "krss-plugin"
SEARCH_API = "https://api.github.com/search/repositories"
RAW_BASE = "https://raw.githubusercontent.com"
USER_AGENT = "krss-community-catalog"
MAX_REGISTRY_BYTES = 4 << 20
MAX_PAGES = 10  # GitHub Search API 单查询最多 1000 条


class FetchError(RuntimeError):
    """非 404 的网络 / 服务端错误。"""


def fetch_url(url: str, token: str = "", timeout: int = 20) -> bytes:
    headers = {"User-Agent": USER_AGENT}
    if token:
        headers["Authorization"] = f"Bearer {token}"
        headers["Accept"] = "application/vnd.github+json"
    req = urllib.request.Request(url, headers=headers)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return resp.read()


def fetch_optional_raw(repo: str, branch: str, filename: str, raw_base: str = RAW_BASE) -> bytes | None:
    """读取仓库根原始文件；404 返回 None，其余错误抛 FetchError。"""
    branch_path = "/".join(urllib.parse.quote(seg, safe="") for seg in branch.strip("/").split("/"))
    url = f"{raw_base.rstrip('/')}/{repo}/{branch_path}/{filename}"
    try:
        return fetch_url(url, timeout=15)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            return None
        raise FetchError(f"{repo}/{filename} 返回 HTTP {exc.code}") from exc
    except (urllib.error.URLError, TimeoutError, OSError) as exc:
        raise FetchError(f"{repo}/{filename} 网络失败: {exc}") from exc


def clean_str(value: Any) -> str:
    return value.strip() if isinstance(value, str) else ""


def clean_list(value: Any) -> list[str]:
    if not isinstance(value, list):
        return []
    out: list[str] = []
    for item in value:
        if isinstance(item, str) and item.strip():
            out.append(item.strip())
    return out


def clean_relative_plugins(value: Any) -> list[dict[str, str]]:
    if not isinstance(value, list):
        return []
    out: list[dict[str, str]] = []
    for raw in value:
        if not isinstance(raw, dict):
            continue
        url = clean_str(raw.get("url"))
        if not url:
            continue
        entry = {"url": url}
        min_version = clean_str(raw.get("minVersion"))
        if min_version:
            entry["minVersion"] = min_version
        out.append(entry)
    return out


def compact_entry(entry: dict[str, Any]) -> dict[str, Any]:
    """去掉空值，保持输出紧凑稳定。"""
    return {k: v for k, v in entry.items() if v not in ("", None, [], {})}


def plugin_entry(repo: str, branch: str, raw: dict[str, Any]) -> dict[str, Any] | None:
    pid = clean_str(raw.get("id"))
    if not pid:
        return None
    platforms = sorted(
        k.strip()
        for k in (raw.get("platforms") or {})
        if isinstance(k, str) and k.strip()
    ) if isinstance(raw.get("platforms"), dict) else []
    network = raw.get("network") if isinstance(raw.get("network"), dict) else {}
    hosts = clean_list(network.get("hosts"))
    entry: dict[str, Any] = {
        "id": pid,
        "name": clean_str(raw.get("name")) or pid,
        "description": clean_str(raw.get("description")),
        "version": clean_str(raw.get("version")),
        "author": clean_str(raw.get("author")),
        "icon": clean_str(raw.get("icon")),
        "iconUrl": clean_str(raw.get("iconUrl")),
        "homepage": clean_str(raw.get("homepage")),
        "readmeUrl": clean_str(raw.get("readmeUrl")),
        "repo": repo,
        "branch": branch,
        "permissions": clean_list(raw.get("permissions")),
        "hosts": hosts,
        "sdkVersion": clean_str(raw.get("sdkVersion")),
        "minHostVersion": clean_str(raw.get("minHostVersion")),
        "platforms": platforms,
    }
    return compact_entry(entry)


def bundle_entry(repo: str, branch: str, raw: dict[str, Any], scope: str) -> dict[str, Any] | None:
    bid = clean_str(raw.get("id"))
    if not bid:
        return None
    plugins = clean_relative_plugins(raw.get("plugins"))
    if not plugins:
        return None
    entry: dict[str, Any] = {
        "kind": "bundle",
        "bundleScope": scope,
        "bundleId": bid,
        "name": clean_str(raw.get("name")) or bid,
        "description": clean_str(raw.get("description")),
        "author": clean_str(raw.get("author")),
        "icon": clean_str(raw.get("icon")),
        "homepage": clean_str(raw.get("homepage")),
        "repo": repo,
        "branch": branch,
        "plugins": plugins,
    }
    return compact_entry(entry)


def fetch_repo_entries(repo_meta: dict[str, Any], raw_base: str) -> tuple[str, list[dict[str, Any]] | None]:
    """返回 (full_name, entries)；entries 为 None 表示读取失败，调用方保留旧条目。"""
    full_name = clean_str(repo_meta.get("full_name"))
    branch = clean_str(repo_meta.get("default_branch")) or "main"
    if not full_name or "/" not in full_name:
        return full_name, None
    try:
        reg_raw = fetch_optional_raw(full_name, branch, "registry.json", raw_base)
        bundle_raw = fetch_optional_raw(full_name, branch, "bundle.json", raw_base)
    except FetchError as exc:
        print(f"[warn] {full_name}: {exc}，保留上一版条目（如有）", file=sys.stderr)
        return full_name, None

    entries: list[dict[str, Any]] = []
    reg_exists = False
    if reg_raw is not None:
        try:
            reg = json.loads(reg_raw)
        except json.JSONDecodeError as exc:
            print(f"[warn] {full_name}: registry.json 解析失败: {exc}，保留上一版条目（如有）", file=sys.stderr)
            return full_name, None
        if not isinstance(reg, dict):
            print(f"[warn] {full_name}: registry.json 顶层不是对象，保留上一版条目（如有）", file=sys.stderr)
            return full_name, None
        reg_exists = True
        plugins_raw = reg.get("plugins")
        if isinstance(plugins_raw, list):
            for raw in plugins_raw:
                if not isinstance(raw, dict):
                    continue
                entry = plugin_entry(full_name, branch, raw)
                if entry:
                    entries.append(entry)
        bundles_raw = reg.get("bundles")
        if isinstance(bundles_raw, list):
            for raw in bundles_raw:
                if not isinstance(raw, dict):
                    continue
                entry = bundle_entry(full_name, branch, raw, "registry")
                if entry:
                    entries.append(entry)

    if bundle_raw is not None:
        try:
            manifest = json.loads(bundle_raw)
        except json.JSONDecodeError as exc:
            print(f"[warn] {full_name}: bundle.json 解析失败: {exc}，保留上一版条目（如有）", file=sys.stderr)
            return full_name, None
        if not isinstance(manifest, dict):
            print(f"[warn] {full_name}: bundle.json 顶层不是对象，保留上一版条目（如有）", file=sys.stderr)
            return full_name, None
        entry = bundle_entry(full_name, branch, manifest, "repo")
        if entry:
            entries.append(entry)

    if reg_exists:
        # registry 存在但没有可发现条目（空 registry 且无 bundle）不算插件仓，不塞占位。
        return full_name, entries
    if len(entries) > 0:
        # 只有仓库根 bundle.json：与宿主当前探测逻辑一致，bundle 条目 id 用仓库 full_name。
        return full_name, entries

    # 没有可用 registry / bundle：仓库级占位（前端不可安装，只展示仓库简介）。
    placeholder: dict[str, Any] = {
        "placeholder": True,
        "name": clean_str(repo_meta.get("name")) or full_name.split("/", 1)[-1],
        "description": clean_str(repo_meta.get("description")),
        "homepage": clean_str(repo_meta.get("html_url")),
        "repo": full_name,
        "branch": branch,
    }
    return full_name, [compact_entry(placeholder)]


def search_repos(topic: str, token: str) -> tuple[list[dict[str, Any]], bool]:
    """返回 (仓库列表, 是否完整)。只有完整结果才移除已消失仓库，否则保留上一版。"""
    q = urllib.parse.quote(f"topic:{topic}")
    repos: list[dict[str, Any]] = []
    complete = True
    for page in range(1, MAX_PAGES + 1):
        url = f"{SEARCH_API}?q={q}&per_page=100&page={page}"
        try:
            data = json.loads(fetch_url(url, token=token, timeout=25))
        except Exception as exc:  # noqa: BLE001 - 整次搜索失败直接让 workflow 失败并保留旧 dist
            raise RuntimeError(f"GitHub Search API 第 {page} 页失败: {exc}") from exc
        items = data.get("items") if isinstance(data, dict) else None
        if not isinstance(items, list):
            raise RuntimeError(f"GitHub Search API 第 {page} 页返回结构异常")
        repos.extend(item for item in items if isinstance(item, dict))
        if len(items) < 100:
            break
    else:
        complete = False
    if len(repos) >= MAX_PAGES * 100:
        complete = False
    return repos, complete


def load_previous(path: str | None) -> dict[str, list[dict[str, Any]]]:
    if not path or not os.path.exists(path):
        return {}
    try:
        with open(path, "r", encoding="utf-8") as fh:
            data = json.load(fh)
    except (OSError, json.JSONDecodeError) as exc:
        print(f"[warn] 读取上一版目录失败，忽略: {exc}", file=sys.stderr)
        return {}
    out: dict[str, list[dict[str, Any]]] = {}
    if not isinstance(data, dict) or not isinstance(data.get("plugins"), list):
        return out
    for entry in data["plugins"]:
        if not isinstance(entry, dict):
            continue
        repo = clean_str(entry.get("repo"))
        if repo:
            out.setdefault(repo, []).append(entry)
    return out


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", required=True, help="输出 community.json 路径")
    parser.add_argument("--previous", help="上一版 community.json 路径（用于失败仓库保留旧条目）")
    parser.add_argument("--topic", default=DEFAULT_TOPIC)
    parser.add_argument("--token", default=os.environ.get("GITHUB_TOKEN", ""))
    parser.add_argument("--raw-base", default=RAW_BASE, help="raw 文件基地址（默认 GitHub raw；自建镜像 / 本地测试可覆盖）")
    args = parser.parse_args()

    token = (args.token or "").strip()
    previous = load_previous(args.previous)
    repos, complete = search_repos(args.topic, token)

    repo_meta_by_name: dict[str, dict[str, Any]] = {}
    for meta in repos:
        name = clean_str(meta.get("full_name"))
        if name and name not in repo_meta_by_name:
            repo_meta_by_name[name] = meta

    entries_by_repo: dict[str, list[dict[str, Any]]] = {}
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        futures = [pool.submit(fetch_repo_entries, meta, args.raw_base) for meta in repo_meta_by_name.values()]
        for fut in concurrent.futures.as_completed(futures):
            full_name, entries = fut.result()
            if not full_name:
                continue
            if entries is None:
                old = previous.get(full_name)
                if old:
                    entries_by_repo[full_name] = old
                continue
            entries_by_repo[full_name] = entries

    # 搜索被截断（>1000 条）或不完整时，保留上一版里没扫到的仓库，避免目录缩水。
    if not complete:
        for full_name, old in previous.items():
            if full_name not in entries_by_repo and full_name not in repo_meta_by_name:
                entries_by_repo[full_name] = old

    plugins: list[dict[str, Any]] = []
    for repo in sorted(entries_by_repo):
        plugins.extend(sorted(
            entries_by_repo[repo],
            key=lambda e: (e.get("kind", ""), e.get("id", ""), e.get("bundleId", "")),
        ))

    catalog = {
        "version": 1,
        "generatedAt": dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "plugins": plugins,
    }
    os.makedirs(os.path.dirname(os.path.abspath(args.output)), exist_ok=True)
    payload = json.dumps(catalog, ensure_ascii=False, separators=(",", ":")) + "\n"
    with open(args.output, "w", encoding="utf-8") as fh:
        fh.write(payload)
    print(f"wrote {args.output}: {len(plugins)} entries, {len(payload.encode('utf-8'))} bytes, search_complete={complete}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
