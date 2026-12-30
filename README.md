# Krss 插件仓库（官方）

这里是 Krss 的**官方插件仓库**。插件用 Go 编写，依赖公共 SDK
`github.com/kue02/krss/sdk`，编译成独立可执行文件，由 Krss 以外部插件方式加载。

## 目录

```
registry.json          插件注册表（Krss 插件页从这里搜索/安装）
plugins/<id>/          每个插件一个目录，各自是独立 Go module
  go.mod
  main.go
  plugin.json          外部插件清单（见 Krss docs/plugins/manifest.md）
scripts/build.sh       跨平台编译 + 打包 dist/<id>/<version>/<os>_<arch>.zip
.github/workflows/release.yml  tag 触发构建与发布
```

## 清单约定（plugin.json）

扫码登录动作（`settings.groups[].actions[]` 里 `result: "qr"`）必须声明 `loginSite`，
取值与 `credentialSites` 同 key（如 `"bilibili"` / `"zhihu"`）。宿主只按这类动作在
收藏来源弹窗挂「扫码登录」入口；`loginSite` 留空或写错站点，对应来源卡片就不会出现
扫码登录按钮。

## 出网域名清单审计（network.hosts）

`network.hosts` 同时用于安装时展示、宿主代抓白名单和默认的站点凭证身份推导，写错/漏写会让
用户看到的“将要访问的主机”不准确，或把基础设施域名（CDN/边缘节点）误当成凭证站点。仓库用
“静态声明 + 运行时观察”两道工序维护它（参考 Figma 的 `networkAccess.allowedDomains` 必填
理由、Chrome 扩展 host permissions 的显式声明，以及 GitHub Actions / CI egress 防火墙的
先 Monitor 审计再固化为 allowlist）：

1. **静态检查（CI 必跑）**：`python3 scripts/audit_hosts.py --check`
   - 扫描各插件非测试 `.go` 源码的字符串字面量，提取 URL 主机与域名常量，校验
     `plugin.json` 的 `network.hosts` 是否覆盖（支持 `*` 与后缀匹配）。
   - 纯元数据链接（GitHub 仓库/主页）和命名空间自动忽略；只在源码里拼给前端加载、插件进程
     不请求的域名，必须写进 `scripts/audit_hosts_exceptions.json` 并注明原因。
   - 多基础设施域名插件用顶层 `credentialSites` 显式限定「用户凭证站点」（如
     `cloudflare-tunnel` 声明 `cloudflare.com`/`trycloudflare.com`/`argotunnel.com` 三个
     出网后缀，但 `credentialSites` 只保留 `cloudflare.com`），secret 字段也可写
     `"site": "cloudflare.com"` 明确归属。
2. **运行时观察（发布前核对）**：`python3 scripts/audit_hosts.py --observe --run "<命令>"`
   - 启动只记录、不解密 TLS 的本地 HTTP/HTTPS 代理，打印/汇总真正访问过的主机；
     Krss 会把宿主机的 `HTTP_PROXY`/`HTTPS_PROXY` 透传给外部插件进程，操作一遍插件功能即可
     收集实际出网域名。
   - 限制：只覆盖走 HTTP(S) 代理的客户端；UDP/QUIC、自带网络栈的嵌入式库（`tsnet`、
     `cloudflared` 的传输层）或忽略代理变量的程序不会被看到，需要结合依赖源码审计或抓包确认
     （`cloudflare-tunnel` 的 `argotunnel.com` 等即通过审计嵌入依赖补全）。
   - macOS 普通插件的沙箱仅放行宿主 API 的本地回环端口；要在 macOS 本机用观察代理测 Krss
     插件，可用 `--bind` 指定局域网地址，Linux/Windows 无此限制。

## registry.json 由脚本自动生成

`registry.json` **不要手写**。它由 `scripts/gen-registry.py` 扫描 `plugins/*/plugin.json`
和 `dist/` 里的构建产物生成；打 tag 发版时 GitHub Actions 会自动重建并提交到 `main`。
所以新增插件只有两步：

1. 新建 `plugins/<id>/`（`plugin.json` + `main.go` + `go.mod`）；
2. 打 tag 发版（`v<版本>`），CI 构建各平台包、上传 Release、重建 `registry.json`。

Krss 插件页读的就是这份 `registry.json`，仓库里有哪些插件，商店就显示哪些，不需要手动登记。
标签发版时发布工作流会用 GitHub Actions Secret `KRSS_PLUGIN_SIGNING_PRIVATE_KEY` 给每个平台包写
Ed25519 签名（keyId `official-2026-12`），并回写 `registry.json` 到 `main`。
本机也可以随时校验/生成：

```bash
python3 scripts/gen-registry.py          # 生成
python3 scripts/gen-registry.py --check  # 校验是否最新（CI 用）
```

生成后的结构：

```jsonc
{
  "version": 1,
  "generatedAt": "2026-12-03T00:00:00Z",
  "plugins": [
    {
      "id": "bark",
      "name": "Bark 推送",
      "description": "...",
      "version": "0.0.1",
      "author": "Krss",
      "tier": "official",
      "platforms": {
        "darwin-arm64": { "url": "https://github.com/.../bark-0.0.1-darwin_arm64.zip", "sha256": "...", "size": 2861261 }
      }
    }
  ]
}
```

## 本地开发

SDK 随 Krss 仓 `sdk/` 以子目录 module 发布（tag 形如 `sdk/vX.Y.Z`）。SDK 已发版后直接：

```bash
go get github.com/kue02/krss/sdk@v0.1.3
```

当前多数插件基于 SDK `v0.1.3` 构建（Linux `RLIMIT_NPROC` 上调至 4096，避免 Go 插件建线程 `newosproc` 失败）；Miniflux 适配插件基于 SDK `v0.1.6`（新增轻量订阅元数据同步 `op=feeds`）。

有插件依赖尚未打 tag 的 SDK 能力（`cloudflare-tunnel` / `tailscale` 的 `remote.access`，以及 `bilicomments` / `zhihucomments` / `deepl` 的凭证与翻译能力）：仓库根 `sdk/` 是同批 Krss `sdk/` 的源副本（当前 `0.1.9`），这些插件的 `go.mod` 通过相对 `replace github.com/kue02/krss/sdk => ../../sdk` 引用，CI 克隆本仓即可构建、无需本机 Krss 检出，也不依赖新的 SDK tag；待 SDK 对应版本发布后再切回正式模块版本并移除 `replace` 与副本。

SDK 尚未发对应 tag 时，用 workspace 指向本机 Krss 的 `sdk/` 目录（见 `go.work.example`）：

```bash
cp go.work.example go.work
# 编辑 go.work 里 ../krss/sdk 的路径
cd plugins/hello-menu && go build ./...
```

## 打包

```bash
./scripts/build.sh            # 全部插件，四个平台
./scripts/build.sh hello-menu # 指定插件
```
