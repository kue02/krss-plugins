# Krss 插件仓库（官方）

这里是 Krss 的**官方插件仓库**。插件用 Go 编写，依赖公共 SDK
`github.com/kue02/krss/sdk`，编译成独立可执行文件，由 Krss 以外部插件方式加载。

## 插件列表

当前 25 个官方插件，在 Krss「设置 → 插件 → 发现」里一键安装 / 更新（各插件的版本、安装包与签名以 [`registry.json`](registry.json) 为准）：

| 插件 | id | 说明 |
| --- | --- | --- |
| [Bark 推送](plugins/bark/README.md) | `bark` | 把订阅条目推送到手机（Bark） |
| [B 站评论](plugins/bilicomments/README.md) | `bilicomments` | 作为 Krss 的 B 站评论来源，向宿主内置评论区提供视频评论数据 |
| [Cloudflare 隧道](plugins/cloudflare-tunnel/README.md) | `cloudflare-tunnel` | 通过 Cloudflare Tunnel 把本机 Krss 开放到外网（临时隧道或自有域名） |
| [DeepL 翻译](plugins/deepl/README.md) | `deepl` | 用 DeepL API 作为 Krss 的翻译通道（支持 Free / Pro 套餐） |
| [GitHub 头像](plugins/githubavatar/README.md) | `githubavatar` | 显示 GitHub 作者头像与仓库项目头像，可设置主头像与订阅图标右下角小徽标 |
| [Miniflux 适配](plugins/miniflux/README.md) | `miniflux` | 把 Miniflux 实例的订阅与条目双向同步到 Krss（含回写已读 / 星标、新建 / 修改 / 删除订阅） |
| [纸感屏幕](plugins/paper-screen/README.md) | `paper-screen` | 把整页界面调成纸质观感：色调、纸纹颗粒、压暗与灰度 |
| [Google Reader API、Fever API 适配](plugins/reader-api/README.md) | `reader-api` | 把 Krss 开放为 Google Reader API 与 Fever API 服务端，供 Reeder、NetNewsWire、ReadYou 等第三方阅读器连接 |
| [RSSHub 适配](plugins/rsshub/README.md) | `rsshub` | 用 RSSHub 路由抓取没有原生 RSS 的站点 |
| [只读分享链接](plugins/share-links/README.md) | `share-links` | 把视图、文件夹或订阅组合成匿名只读网页、JSON 与 Atom 链接 |
| [Tailscale](plugins/tailscale/README.md) | `tailscale` | 通过 Tailscale 内网 HTTPS 或 Funnel 公网访问 Krss |
| [VS Code 主题商店](plugins/vscode-theme-store/README.md) | `vscode-theme-store` | 从 VS Code Marketplace 搜索配色主题，一键导入到主题库 |
| [微信公众号正文](plugins/wechatread/README.md) | `wechatread` | 抓取公众号文章正文并提供原文渲染 |
| [YouTube 评论](plugins/youtubecomments/README.md) | `youtubecomments` | 在视频详情页显示 YouTube 视频评论 |
| [知乎评论](plugins/zhihucomments/README.md) | `zhihucomments` | 提供知乎文章 / 回答 / 想法的评论数据（需登录），由宿主内置评论区渲染 |
| [Google 翻译（FREE）](plugins/google-translate/README.md) | `google-translate` | 免密钥的 Google 翻译通道，出网走宿主代抓 |
| [微软翻译（FREE）](plugins/microsoft-translate/README.md) | `microsoft-translate` | 免密钥的微软翻译通道，出网走宿主代抓 |
| [有道翻译（FREE）](plugins/youdao-translate/README.md) | `youdao-translate` | 免密钥的有道翻译通道，出网走宿主代抓 |
| [B 站翻译（FREE）](plugins/bilibili-translate/README.md) | `bilibili-translate` | 免密钥的 B 站翻译通道，出网走宿主代抓 |
| [R18 保护](plugins/r18guard/README.md) | `r18guard` | 标为 R18 的订阅在列表里整卡模糊，支持订阅 / 文件夹标记与设置开关 |
| [Nowledge Mem 外部记忆](plugins/nowledge-mem/README.md) | `nowledge-mem` | 只读接入本机 Nowledge Mem，作为推荐排序的外部记忆 Provider |
| [GitHub 星标](plugins/githubstars/README.md) | `githubstars` | 收藏来源：GitHub 星标仓库与 Gist，含 release 平台识别与正文解析 |
| [B 站收藏](plugins/bilibilifavorites/README.md) | `bilibilifavorites` | 收藏来源：B 站自建 / 关注收藏夹、收藏的收藏夹与合集 |
| [X 书签](plugins/xfavorites/README.md) | `xfavorites` | 收藏来源：X（Twitter）书签分页拉取与取消收藏 |
| [知乎收藏](plugins/zhihufavorites/README.md) | `zhihufavorites` | 收藏来源：知乎自建 / 关注收藏夹、赞同动态与划线 |

### 插件包

| 插件包 | id | 成员 |
| --- | --- | --- |
| [开箱即用](bundles/starter.json) | `starter` | B 站评论、YouTube 评论、知乎评论、RSSHub 适配、GitHub 头像 |
| [YYDS！必装](bundles/yyds.json) | `yyds` | B 站评论、YouTube 评论、RSSHub 适配、GitHub 头像、纸感屏幕 |

`plugins/hello-menu/` 是最小示例插件（「打个招呼」），只作写插件的模板，不进 `registry.json`。

## 目录

```
registry.json          插件注册表（Krss 插件页从这里搜索/安装）
bundles/<id>.json      插件包清单（由 gen-registry.py 合并进 registry.json 的 bundles[]）
plugins/<id>/          每个插件一个目录，各自是独立 Go module
  go.mod
  main.go
  plugin.json          外部插件清单（见 Krss docs/plugins/manifest.md）
  README.md            插件详情页展示文档
  CHANGELOG.md         插件自己的更新日志（Keep a Changelog，版本节同时用作该插件 Release 说明）
scripts/build.sh       跨平台编译 + 打包 dist/<id>/<version>/<os>_<arch>.zip
.github/workflows/release.yml  tag 触发构建与发布
```

## 清单约定（plugin.json）

扫码登录动作（`settings.groups[].actions[]` 里 `result: "qr"`）必须声明 `loginSite`，
取值与 `credentialSites` 同 key（如 `"bilibili"` / `"zhihu"`）。宿主只按这类动作在
收藏来源弹窗挂「扫码登录」入口；`loginSite` 留空或写错站点，对应来源卡片就不会出现
扫码登录按钮。

## 兼容声明检查（CI 必跑）

改插件或发版前运行：

```bash
python3 scripts/check-compat.py          # 检查
python3 scripts/check-compat.py --fix    # 自动修复被误改的兼容声明字段
```

规则：

- 三条版本线独立：Krss 本体 `1.x`，SDK `0.1.x`，单个插件 `0.0.1` → `0.0.9`；不得串号。
- `SDKMinCompatibleVersion` 必须等于已发布官方插件历史最低 `sdkVersion`（当前 `0.1.3`），不能提前抬高把老插件拒之门外。
- 已发布版本的 `sdkVersion` / `minHostVersion` 不可修改；需要新能力必须递增插件版本再改声明。
- 新插件 / 未发布版本的 `sdkVersion` 跟随当前 `SDKVersion`；`minHostVersion` 只写第一个包含所需宿主能力的版本（本批能力为 `1.5.0-dev.1`）。
- `publish: true` 的插件必须有 README、含当前版本节的 CHANGELOG、有效图标文件。
- 插件单插件独立发版，只给有改动的插件递增版本并打 `<plugin-id>/v<版本>` 标签，不再整仓批量发版。

更多约定见 [`AGENTS.md`](AGENTS.md) 与 Krss 仓库 `docs/dev/发版规则.md`。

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

`registry.json` **不要手写**。它由 `scripts/gen-registry.py` 扫描 `plugins/*/plugin.json`、
`bundles/*.json` 和 `dist/` 里的构建产物生成；打 per-plugin 标签发版时 GitHub Actions 会自动重建并提交到 `main`。
所以新增插件只有两步：

1. 新建 `plugins/<id>/`（`plugin.json` + `main.go` + `go.mod`）；
2. 打 per-plugin 标签 `<plugin-id>/v<版本>`（如 `bark/v0.0.2`），CI 只构建该插件四平台包、
   上传对应 Release、重建 `registry.json`。Release 正文取 `plugins/<id>/CHANGELOG.md` 中
   与标签版本一致的小节（`scripts/release-notes.py`），未写对应小节会直接失败。

发版只给有改动的插件打标签并递增它自己的 `version`：插件版本从 `0.0.1` 起，
按 `0.0.1` → `0.0.2` → `0.0.3` … 依次递增（不因新功能升 `0.1.0`，也不跳号）；
不再用全仓统一版本号，其他插件不构建、不发 Release、不动它们的版本与更新日志。

Krss 插件页读的就是这份 `registry.json`，仓库里有哪些插件，商店就显示哪些，不需要手动登记。
标签发版时发布工作流会用 GitHub Actions Secret `KRSS_PLUGIN_SIGNING_PRIVATE_KEY` 给每个平台包写
Ed25519 签名（keyId `official-2026-12`），并回写 `registry.json` 到 `main`。
平台包下载地址按插件分目录：`https://github.com/<owner>/<repo>/releases/download/<plugin-id>/v<version>/<artifact>.zip`。

本机也可以随时校验/生成：

```bash
python3 scripts/gen-registry.py            # 生成
./scripts/check-registry.sh                # 校验是否最新（CI 用，元数据/平台地址口径）
./scripts/check-registry.sh --check-hashes # 额外比对每个平台包的 sha256/size
```

生成后的结构：

```jsonc
{
  "version": 1,
  "generatedAt": "2026-12-03T00:00:00Z",
  "bundles": [
    {
      "schemaVersion": 1,
      "id": "starter",
      "name": "开箱即用",
      "description": "...",
      "author": "Krss",
      "icon": "package",
      "homepage": "https://github.com/kue02/krss-plugins",
      "plugins": [
        { "url": "https://raw.githubusercontent.com/kue02/krss-plugins/main/registry.json#bilicomments" }
      ]
    }
  ],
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

## 社区插件发现目录（dist 分支 community.json）

`topic:krss-plugin` 的社区插件由 [Community Catalog 工作流](.github/workflows/community-catalog.yml)
每 30 分钟扫描一次：用 `GITHUB_TOKEN` 调 GitHub Search API，并发读取各仓库默认分支根目录的
`registry.json` / `bundle.json`，把**轻量发现索引**写到独立 `dist` 分支的 `community.json`：

- 只含展示与发现字段（id / 名称 / 描述 / 版本 / 作者 / repo / branch / 权限 / hosts / 平台名等）；
- **不包含**平台包下载地址、sha256、签名、README 正文，这些安装时再按来源仓库的完整 registry 按需读取；
- 不放进 `main`、不合并进官方 `registry.json`，避免每次官方发版解析整份大索引；
  raw 地址为 `https://raw.githubusercontent.com/kue02/krss-plugins/dist/community.json`；
- 单个仓库读取失败时保留上一版目录中该仓库的条目；搜索被 1000 条上限截断时同样保留旧条目。

本地生成 / 验证：

```bash
python3 scripts/gen-community-catalog.py --output /tmp/community.json
```

### 插件包（bundles/）

`bundles/<id>.json` 一个文件声明一个插件包，格式与仓库根 `bundle.json` 同构：

- `schemaVersion` 固定 `1`；`id` 必须与文件名一致且在包内唯一、不得与插件 id 重复；`name` 必填；`plugins` 为 1..64 个成员。
- 成员必须使用链接格式 `{ "url": "https://.../registry.json#<plugin-id>", "minVersion": "可选" }`，不再接受裸 id；链接指向其他仓库的 registry.json 可实现跨仓库混放。
- 指向本仓库 `https://raw.githubusercontent.com/kue02/krss-plugins/main/registry.json` 的成员会在生成时校验插件 id 存在，防止死链。

## 本地开发

SDK 随 Krss 仓 `sdk/` 以子目录 module 发布（tag 形如 `sdk/vX.Y.Z`，当前最新已发布 tag 为 `sdk/v0.1.8`）。第三方插件直接：

```bash
go get github.com/kue02/krss/sdk@v0.1.8
```

新插件与使用本批新能力的插件声明 SDK `0.1.8`，未改动的已发布旧插件保留原 `0.1.7` / 宿主版本声明；仓库根 `sdk/` 为同步源副本，各插件 `go.mod` 通过相对
`replace github.com/kue02/krss/sdk => ../../sdk` 引用，CI 克隆本仓即可构建、无需本机 Krss
检出。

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
