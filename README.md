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

有插件依赖尚未打 tag 的 SDK 能力（`cloudflare-tunnel` / `tailscale` 的 `remote.access`，以及 `bilicomments` / `zhihucomments` / `deepl` 的凭证与翻译能力）：仓库根 `sdk/` 是同批 Krss `sdk/` 的源副本（当前 `0.1.7`），这些插件的 `go.mod` 通过相对 `replace github.com/kue02/krss/sdk => ../../sdk` 引用，CI 克隆本仓即可构建、无需本机 Krss 检出，也不依赖新的 SDK tag；待 SDK 对应版本发布后再切回正式模块版本并移除 `replace` 与副本。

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
