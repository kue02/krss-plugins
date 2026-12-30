#!/usr/bin/env python3
"""插件出网域名审计工具。

职责：
  1. 静态检查（--check，CI 必跑）：从插件源码字符串字面量里提取 http(s)/ws(s) 主机名和
     明确的域名常量，校验 manifest.network.hosts 是否覆盖；误报（只拼给前端加载、不经过
     插件出网）在 scripts/audit_hosts_exceptions.json 里逐条写明原因。
  2. 运行时观察（--observe）：启动一个只记录、不解密 TLS 的本地 HTTP/HTTPS 代理，
     通过 HTTP_PROXY/HTTPS_PROXY 让插件进程经过它，汇总真正访问过的域名（CONNECT 的
     主机名 / 明文 HTTP 的 Host）。脚本不改 Krss 宿主，Krss 会把宿主的代理环境变量
     透传给外部插件进程，所以可用于“先观察、再声明”清单核对。

限制（文档里也写清楚，避免把观察结果当 oracle）：
  - 只覆盖走 HTTP(S) 代理的客户端；QUIC/UDP、自己实现网络栈的嵌入式库（例如 tsnet /
    自带传输的 cloudflared）或显式忽略代理变量的程序不会出现在结果里，需要结合依赖源码
    审计或抓包确认。
  - macOS 上 Krss 的普通插件沙箱只放行宿主 API 的本地回环端口，若要让插件连本地观察
    代理，可把 --bind 设为局域网 IP 或使用后续宿主审计能力；Linux/Windows 无此限制。
"""
from __future__ import annotations

import argparse
import json
import os
import pathlib
import re
import select
import socket
import socketserver
import subprocess
import sys
import threading
import urllib.parse
from collections import Counter

ROOT = pathlib.Path(__file__).resolve().parent.parent
PLUGINS_DIR = ROOT / "plugins"
EXCEPTIONS_FILE = ROOT / "scripts" / "audit_hosts_exceptions.json"

# XML/SVG/JSON schema 等纯标识符命名空间不是出网请求。
IGNORED_HOSTS = {
    "www.w3.org",
    "w3.org",
    "schemas.android.com",
    "json-schema.org",
    "purl.org",
    "creativecommons.org",
    "ns.adobe.com",
    # 插件 manifest / 源码里的作者仓库、主页与文档链接，不是运行时出网；真正会访问
    # github.com 的插件（如 githubavatar）仍会在 network.hosts 显式声明。
    "github.com",
    "golang.org",
}
IGNORED_SUFFIXES = (
    ".example", ".test", ".invalid", ".localhost", ".local",
)
PLACEHOLDER_HOSTS = {
    "example.com", "example.org", "example.net", "example.edu",
    "localhost", "host", "domain", "fake-host", "test-host",
}
# 只用常见公网 TLD 识别“裸域名常量”，避免把 plugin.json / go.mod 这类文件名当域名。
KNOWN_TLDS = {
    "com", "net", "org", "cn", "io", "dev", "app", "co", "tv", "me", "ai",
    "xyz", "info", "biz", "us", "uk", "de", "jp", "cloud", "site", "online",
    "tech", "pro", "link", "sh", "top", "cc", "gg", "ly", "so", "to", "uk",
}
URL_RE = re.compile(r"(?i)\b(?:https?|wss?)://([^/\s\"'`<>)]+)")
# RFC 4151 tag URI（如 tag:google.com,2005:reader/item/）是命名空间/条目标识，不是可请求地址。
TAG_URI_RE = re.compile(r"(?i)\btag:[a-z0-9.-]+,\d{4}:[^\s]+")
DOMAIN_RE = re.compile(
    r"(?i)(?<![a-z0-9-])((?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,24})(?![a-z0-9-])"
)
HOST_VALID_RE = re.compile(r"^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$")
IPV4_RE = re.compile(r"^\d{1,3}(?:\.\d{1,3}){3}$")


def canonical_host(raw: str) -> str:
    raw = raw.strip().strip("[]")
    if not raw:
        return ""
    if "@" in raw:
        raw = raw.rsplit("@", 1)[1]
    # protocol-relative / IPv6 bracket / host:port
    if raw.startswith("["):
        end = raw.find("]")
        raw = raw[1:end] if end > 0 else raw.strip("[]")
    elif raw.count(":") == 1:
        raw = raw.split(":", 1)[0]
    host = raw.strip().rstrip(".").lower()
    if not host:
        return ""
    if host == "localhost" or IPV4_RE.match(host) or ":" in host:
        return ""
    if not HOST_VALID_RE.match(host):
        return ""
    if host in IGNORED_HOSTS or any(host == s.lstrip(".") or host.endswith(s) for s in IGNORED_SUFFIXES):
        return ""
    if host in PLACEHOLDER_HOSTS or any(p in host for p in ("example.com", "example.org", "example.net")):
        return ""
    if any(host.startswith(p + ".") for p in ("example", "test", "fake")):
        return ""
    return host


def extract_host_candidates(source: str) -> set[str]:
    """从 Go 源码里提取字符串字面量中的 URL 主机与域名常量（跳过注释）。"""
    literals: list[str] = []
    i, n = 0, len(source)
    while i < n:
        ch = source[i]
        if ch == "/" and i + 1 < n and source[i + 1] == "/":
            j = source.find("\n", i + 2)
            i = n if j < 0 else j + 1
            continue
        if ch == "/" and i + 1 < n and source[i + 1] == "*":
            j = source.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        if ch == "`":
            j = source.find("`", i + 1)
            if j < 0:
                break
            literals.append(source[i + 1:j])
            i = j + 1
            continue
        if ch == '"':
            buf = []
            j = i + 1
            while j < n:
                c = source[j]
                if c == "\\" and j + 1 < n:
                    nxt = source[j + 1]
                    if nxt in ('"', "\\"):
                        buf.append(nxt)
                    elif nxt == "n":
                        buf.append("\n")
                    elif nxt == "t":
                        buf.append("\t")
                    else:
                        buf.append(nxt)
                    j += 2
                    continue
                if c == '"':
                    break
                buf.append(c)
                j += 1
            literals.append("".join(buf))
            i = j + 1
            continue
        if ch == "'":
            j = i + 1
            while j < n:
                if source[j] == "\\":
                    j += 2
                    continue
                if source[j] == "'":
                    break
                j += 1
            i = j + 1
            continue
        i += 1

    hosts: set[str] = set()
    for lit in literals:
        # Go 原始字符串里的正则转义（\.）不影响域名本身；统一还原后再提取。
        text = TAG_URI_RE.sub(" ", lit.replace("\\.", "."))
        for m in URL_RE.finditer(text):
            host = canonical_host(m.group(1))
            if host:
                hosts.add(host)
        for m in DOMAIN_RE.finditer(text):
            host = canonical_host(m.group(1))
            if host and host.rsplit(".", 1)[-1] in KNOWN_TLDS:
                hosts.add(host)
    return hosts


def plugin_sources(plugin_dir: pathlib.Path) -> list[pathlib.Path]:
    out = []
    for p in sorted(plugin_dir.rglob("*.go")):
        if p.name.endswith("_test.go"):
            continue
        # 跳过测试夹具目录（如果插件把测试数据放在非 _test.go 文件里）。
        if any(part in ("testdata", "fixtures") for part in p.parts):
            continue
        out.append(p)
    return out


def host_covered(host: str, declared: list[str]) -> bool:
    for pattern in declared:
        pattern = pattern.strip().lower().rstrip(".")
        if not pattern:
            continue
        if pattern == "*":
            return True
        pattern = pattern.removeprefix("*.")
        if ":" in pattern and not pattern.startswith("["):
            pattern = pattern.split(":", 1)[0]
        if host == pattern or host.endswith("." + pattern):
            return True
    return False


def load_exceptions() -> dict[str, dict[str, str]]:
    if not EXCEPTIONS_FILE.exists():
        return {}
    data = json.loads(EXCEPTIONS_FILE.read_text(encoding="utf-8"))
    if not isinstance(data, dict):
        raise SystemExit(f"{EXCEPTIONS_FILE} 顶层必须是 JSON 对象")
    return data


def check_all() -> int:
    exceptions = load_exceptions()
    failed = False
    for manifest_path in sorted(PLUGINS_DIR.glob("*/plugin.json")):
        plugin_dir = manifest_path.parent
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        plugin_id = manifest.get("id") or plugin_dir.name
        network = manifest.get("network") or {}
        declared = [str(h) for h in (network.get("hosts") or [])]
        found: set[str] = set()
        locations: dict[str, list[str]] = {}
        entry = exceptions.get(plugin_id, {})
        file_ignores = entry.get("files", {}) if isinstance(entry, dict) else {}
        for rel, reason in (file_ignores.items() if isinstance(file_ignores, dict) else []):
            if not isinstance(reason, str) or not reason.strip():
                raise SystemExit(f"audit_hosts_exceptions.json: {plugin_id}.files[{rel}] 必须写明原因")
        for src in plugin_sources(plugin_dir):
            rel = str(src.relative_to(ROOT))
            if rel in file_ignores:
                continue
            for host in extract_host_candidates(src.read_text(encoding="utf-8", errors="ignore")):
                found.add(host)
                locations.setdefault(host, []).append(rel)
        host_ignores = entry.get("hosts", {}) if isinstance(entry, dict) else {}
        for host, reason in (host_ignores.items() if isinstance(host_ignores, dict) else []):
            if not isinstance(reason, str) or not reason.strip():
                raise SystemExit(f"audit_hosts_exceptions.json: {plugin_id}.{host} 必须写明原因")
            found.discard(host)
        missing = sorted(h for h in found if not host_covered(h, declared))
        if missing:
            failed = True
            print(f"✗ {plugin_id}: network.hosts 未覆盖源码中的域名候选 {missing}")
            for host in missing:
                print(f"    {host}: {', '.join(sorted(set(locations.get(host, []))))}")
            print("    若只是拼接给前端加载/不经过插件出网，在 scripts/audit_hosts_exceptions.json 登记原因；")
            print("    若是真实出网，请补进 plugin.json network.hosts（必要时同步 credentialSites 限定凭证站点）。")
        else:
            print(f"✓ {plugin_id}: {len(found)} 个源码域名候选均被 network.hosts 覆盖/登记忽略")
    return 1 if failed else 0


class ObserveProxy(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True

    def __init__(self, addr, recorder: "HostRecorder"):
        self.recorder = recorder
        super().__init__(addr, ProxyHandler)


class HostRecorder:
    def __init__(self) -> None:
        self.counts: Counter[str] = Counter()
        self.lock = threading.Lock()

    def record(self, host: str) -> None:
        host = canonical_host(host)
        if not host:
            return
        with self.lock:
            self.counts[host] += 1
        print(f"[observe] {host}", flush=True)

    def snapshot(self) -> list[dict[str, object]]:
        with self.lock:
            return [{"host": h, "count": c} for h, c in sorted(self.counts.items())]


class ProxyHandler(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        try:
            line = self.rfile.readline(65536)
            if not line:
                return
            parts = line.decode("latin-1").strip().split(" ")
            if len(parts) < 3:
                return
            method, target, version = parts[0].upper(), parts[1], parts[2]
            headers = []
            while True:
                h = self.rfile.readline(65536)
                if not h or h in (b"\r\n", b"\n"):
                    break
                headers.append(h.decode("latin-1").rstrip("\r\n"))
            if method == "CONNECT":
                hostport = target
                host = hostport
                if hostport.startswith("["):
                    host = hostport[1:hostport.find("]")] if "]" in hostport else hostport
                elif ":" in hostport:
                    host = hostport.rsplit(":", 1)[0]
                self.server.recorder.record(host)
                upstream_host, upstream_port = hostport, 443
                if ":" in hostport and not hostport.endswith("]"):
                    try:
                        p = hostport.rsplit(":", 1)
                        upstream_port = int(p[1])
                        upstream_host = p[0]
                    except ValueError:
                        pass
                upstream_host = upstream_host.strip("[]")
                try:
                    upstream = socket.create_connection((upstream_host, upstream_port), timeout=15)
                except OSError as exc:
                    self.wfile.write(f"HTTP/1.1 502 Bad Gateway\r\nX-Audit-Error: {exc}\r\n\r\n".encode())
                    self.wfile.flush()
                    return
                self.wfile.write(b"HTTP/1.1 200 Connection Established\r\n\r\n")
                self.wfile.flush()
                self._relay(self.connection, upstream)
                return
            # 明文 HTTP 代理请求（GET/HEAD/POST 等，绝对 URI）。
            parsed = urllib.parse.urlsplit(target)
            if not parsed.hostname or parsed.scheme not in ("http", "https"):
                self.wfile.write(b"HTTP/1.1 400 Bad Request\r\n\r\n")
                return
            host = parsed.hostname
            self.server.recorder.record(host)
            port = parsed.port or (443 if parsed.scheme == "https" else 80)
            path = parsed.path or "/"
            if parsed.query:
                path += "?" + parsed.query
            req_lines = [f"{method} {path} HTTP/1.1"]
            has_length = False
            for h in headers:
                if h.lower().startswith("proxy-connection"):
                    continue
                if h.lower().startswith("connection:"):
                    continue
                if h.lower().startswith("content-length:"):
                    has_length = True
                req_lines.append(h)
            req_lines.append("Connection: close")
            payload = ("\r\n".join(req_lines) + "\r\n\r\n").encode("latin-1")
            body = b""
            if has_length:
                for h in headers:
                    if h.lower().startswith("content-length:"):
                        try:
                            length = int(h.split(":", 1)[1].strip())
                        except ValueError:
                            length = 0
                        if 0 < length <= 64 * 1024 * 1024:
                            body = self.rfile.read(length)
                        break
            try:
                upstream = socket.create_connection((host, port), timeout=15)
            except OSError as exc:
                self.wfile.write(f"HTTP/1.1 502 Bad Gateway\r\n\r\n{exc}".encode())
                return
            upstream.sendall(payload + body)
            self._relay_response(upstream, self.connection)
        except OSError:
            return

    @staticmethod
    def _relay(a: socket.socket, b: socket.socket) -> None:
        sockets = [a, b]
        try:
            while True:
                readable, _, _ = select.select(sockets, [], [], 60)
                if not readable:
                    continue
                for s in readable:
                    data = s.recv(65536)
                    if not data:
                        return
                    other = b if s is a else a
                    other.sendall(data)
        except OSError:
            return
        finally:
            for s in (a, b):
                try:
                    s.close()
                except OSError:
                    pass

    @staticmethod
    def _relay_response(upstream: socket.socket, client: socket.socket) -> None:
        try:
            while True:
                data = upstream.recv(65536)
                if not data:
                    break
                client.sendall(data)
        except OSError:
            pass
        finally:
            try:
                upstream.close()
            except OSError:
                pass


def observe(args: argparse.Namespace) -> int:
    recorder = HostRecorder()
    server = ObserveProxy((args.bind, args.port), recorder)
    actual_port = server.server_address[1]
    proxy_url = f"http://{args.bind}:{actual_port}"
    print(f"[observe] 代理监听 {proxy_url}（不解密 TLS，只记录 CONNECT 主机与明文 Host）", flush=True)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    code = 0
    try:
        if args.run:
            env = dict(os.environ)
            for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
                env[key] = proxy_url
            env["NO_PROXY"] = ""
            env["no_proxy"] = ""
            print(f"[observe] 运行: {args.run}", flush=True)
            code = subprocess.call(args.run, shell=True, env=env)
        else:
            print("[observe] 把上面的代理地址配置给 Krss 后操作插件；Ctrl-C 结束并输出汇总", flush=True)
            threading.Event().wait()
    except KeyboardInterrupt:
        pass
    finally:
        server.shutdown()
        server.server_close()
    result = recorder.snapshot()
    print("\n[observe] 观察到的域名:")
    for item in result:
        print(f"  {item['host']}  (×{item['count']})")
    if args.output:
        pathlib.Path(args.output).write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return code


def main() -> int:
    parser = argparse.ArgumentParser(description="Krss 插件出网域名静态审计 / 运行时观察")
    parser.add_argument("--check", action="store_true", help="静态检查所有插件（默认动作，CI 使用）")
    parser.add_argument("--observe", action="store_true", help="启动只记录 HTTP(S) 代理观察真实访问域名")
    parser.add_argument("--bind", default="127.0.0.1", help="观察代理绑定地址（默认 127.0.0.1）")
    parser.add_argument("--port", type=int, default=18099, help="观察代理端口（0=随机，默认 18099）")
    parser.add_argument("--run", help="观察到模式：启动代理后运行该 shell 命令，结束后打印汇总")
    parser.add_argument("--output", help="将观察结果 JSON 写入文件")
    args = parser.parse_args()
    if args.observe:
        return observe(args)
    return check_all()


if __name__ == "__main__":
    sys.exit(main())
