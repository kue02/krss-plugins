# Krss 插件仓库（官方）

这里是 Krss 的**官方插件仓库**。插件用 Go 编写，依赖公共 SDK
`github.com/kue02/krss/sdk`，编译成独立可执行文件，由 Krss 以外部插件方式加载。

## 目录

```
registry.json          插件注册表（Krss 插件页从这里搜索/安装）
bundles/<id>.json      插件包清单（由 gen-registry.py 合并进 registry.json 的 bundles[]）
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

`registry.json` **不要手写**。它由 `scripts/gen-registry.py` 扫描 `plugins/*/plugin.json`、
`bundles/*.json` 和 `dist/` 里的构建产物生成；打 per-plugin 标签发版时 GitHub Actions 会自动重建并提交到 `main`。
所以新增插件只有两步：

1. 新建 `plugins/<id>/`（`plugin.json` + `main.go` + `go.mod`）；
2. 打 per-plugin 标签 `<plugin-id>/v<版本>`（如 `bark/v0.0.2`），CI 只构建该插件四平台包、
   上传对应 Release、重建 `registry.json`。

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


### 插件包（bundles/）

`bundles/<id>.json` 一个文件声明一个插件包，格式与仓库根 `bundle.json` 同构：

- `schemaVersion` 固定 `1`；`id` 必须与文件名一致且在包内唯一、不得与插件 id 重复；`name` 必填；`plugins` 为 1..64 个成员。
- 成员必须使用链接格式 `{ "url": "https://.../registry.json#<plugin-id>", "minVersion": "可选" }`，不再接受裸 id；链接指向其他仓库的 registry.json 可实现跨仓库混放。
- 指向本仓库 `https://raw.githubusercontent.com/kue02/krss-plugins/main/registry.json` 的成员会在生成时校验插件 id 存在，防止死链。

## 本地开发

SDK 随 Krss 仓 `sdk/` 以子目录 module 发布（tag 形如 `sdk/vX.Y.Z`）。SDK 已发版后直接：

```bash
go get github.com/kue02/krss/sdk@v0.1.7
```

当前各插件清单统一声明 SDK `0.1.7`；仓库根 `sdk/` 是同批 Krss `sdk/` 的源副本，各插件 `go.mod`
通过相对 `replace github.com/kue02/krss/sdk => ../../sdk` 引用，CI 克隆本仓即可构建、无需本机 Krss
检出，也不依赖尚未发布的 SDK tag；待 SDK 对应版本发布后再切回正式模块版本并移除 `replace` 与副本。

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
