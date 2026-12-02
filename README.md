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

## registry.json 条目

```jsonc
{
  "id": "hello-menu",
  "name": "打个招呼",
  "tier": "official",              // official | community
  "kind": "action",                // action | classifier | comment | view | ...
  "replaces": "",                  // 可选：覆盖同名内置插件 id
  "icon": "sparkles",
  "summary": { "en": "...", "zh": "..." },
  "versions": [
    {
      "version": "0.1.0",
      "minHostVersion": "0.0.0",
      "platforms": {
        "linux/amd64": { "url": "https://.../linux_amd64.zip", "sha256": "..." },
        "darwin/arm64": { "url": "...", "sha256": "..." }
      }
    }
  ]
}
```

## 本地开发

SDK 尚未发布 tag 时，用 workspace 指向本机 Krss 的 `sdk/` 目录（见 `go.work.example`）：

```bash
cp go.work.example go.work
# 编辑 go.work 里 ../krss/sdk 的路径
cd plugins/hello-menu && go build ./...
```

## 打包

```bash
./scripts/build.sh            # 全部插件，当前三平台
./scripts/build.sh hello-menu # 指定插件
```
