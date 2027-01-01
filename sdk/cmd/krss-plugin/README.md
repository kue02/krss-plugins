# krss-plugin —— Krss 插件作者工具链

Krss 插件作者侧的最小 CLI：脚手架 `init`、静态校验 `validate`、测试包装 `test`。
属于 SDK module（`github.com/kue02/krss/sdk`），随 SDK 一起发布。

## 运行

在 SDK 目录下：

```bash
# 直接跑
go run ./cmd/krss-plugin <命令> [参数]

# 或构建二进制
go build -o krss-plugin ./cmd/krss-plugin
./krss-plugin <命令> [参数]
```

## 命令

### init —— 生成插件骨架

```bash
krss-plugin init <dir> --id <id> --name <名称> [--kind basic|sandbox-view] [--description 文本] [--version 0.0.1] [--force]
```

| 选项 | 说明 |
| --- | --- |
| `--id` | 插件 id：`[A-Za-z0-9][A-Za-z0-9._-]*`，必须与目录名一致 |
| `--name` | 设置页显示名，必填 |
| `--description` | 一句话简介，可省略 |
| `--version` | SemVer，默认 `0.0.1` |
| `--kind` | `basic`（最小动作插件）或 `sandbox-view`（沙箱自绘视图），默认 `basic` |
| `--force` | 目标目录已存在且非空时覆盖生成 |

目录已存在且非空、id/名称/种类/版本不合法时，init 报错退出，不写文件。

### validate —— 静态校验 plugin.json

```bash
krss-plugin validate <dir>
```

读取 `<dir>/plugin.json` 做静态校验：错误输出 `ERROR`、警告输出 `WARN`；有错误时退出码为 1，
只有警告或全部通过时退出码为 0。

校验规则：

- **必填项**：`id` / `name` / `version` / `entrypoint`。
- **id**：字符集合法，且与目录名一致。
- **版本**：`version` / `sdkVersion` / `minHostVersion` 为 SemVer（缺省不限）。
- **权限词**：逐条是 SDK 能力词表（`plugin.IsValidPermission`）；未知词报错，重复声明给警告。
- **provides**：内置能力词放行；自定义 key（`<pluginId>.<name>`）必须格式合法且归属本插件命名空间
  （`plugin.IsBuiltinCapabilityKey` / `IsCustomCapabilityKey` / `CustomCapabilityOwnedBy`）；越权 / 非法 key 报错，重复声明给警告。
- **事件名**：逐条在 SDK 事件名单内（`plugin.ValidEvent`）。
- **replaces**：逐条是已知替换设施（`plugin.IsValidReplaceTarget`）。
- **图标**：`https://` 外链放行；包内相对路径校验扩展名（svg/png/jpg/jpeg/webp/gif/ico/avif）、
  拒绝绝对路径 / `..` 穿越；本地资产缺失给警告（宿主回退默认图标）。
- **entrypoint**：拒绝绝对路径 / `..` 穿越；二进制尚未编译出来给警告（宿主安装时仍会再校验）。
- **contributions**：挂点在 SDK 已知名单内；`refresh` 为已知缓存语义名；`icon` 复用图标规则；
  `page` 富面板只能挂在富面板挂点且需 `ui:custom` 权限；声明式 `panel` 必须带 `action`；
  按钮类贡献必须带 `action`。
- **views**：`kind` 为 `declarative` / `custom`；`custom` 必须声明 `ui:custom`；`entry` 资产存在于 `ui/` 下。
- **areas**：用 SDK 归一化（`plugin.NormalizeAreaContributions`）逐条比对，会被宿主丢弃的贡献报错并给出原因。
- **i18n**：中英字典齐备、键集合一致。
- **network**：声明了 `network` 权限却没给 `network.hosts` 给警告。
- **dependencies**：id 合法、不依赖自己、不重复、`minVersion` 为 SemVer。
- **routes**：`publicRoutes` / `apiRoutes` 前缀语法合法；分别需 `public:http` / `api:http` 权限。

### test —— 包装 go test

```bash
krss-plugin test <dir>
```

在插件目录执行 `go test ./...`，输出透传，退出码与 `go test` 一致；缺 `go.mod` 时给出
`go mod init` + `go get github.com/kue02/krss/sdk` 的引导。

跑测试前会先补齐本地 SDK 解析（见下节「SDK 定位与本地 replace」）：缺 `replace` / `go.sum` 时
从定位到的 SDK 目录补齐，并执行 `go mod tidy` 对齐间接依赖；`go mod tidy` 失败不阻断测试。
插件自身的测试应使用下面的契约断言 helper。

## 契约断言 helper（`sdk/plugin/conformance`）

插件在自己的 `go test` 里调用：

```go
report := conformance.Run(context.Background(), Plugin{}, conformance.Options{})
require.True(t, report.OK(), "%s", report.Error())

conformance.AssertAction(t, action)          // ID / Label 非空
conformance.AssertInvoker(t, action)         // 实现了 Invoker（界面可直调）
conformance.AssertActionResult(t, result)     // kind / level / refresh 合法
```

| Helper | 断言内容 |
| --- | --- |
| `AssertAction(t, action)` | 动作非 nil，ID、Label 非空 |
| `AssertInvoker(t, action)` | 动作实现 `plugin.Invoker` |
| `AssertActionResult(t, result)` | `Kind` 在 SDK 结果种类内；`Level` ∈ `success/error/info`；`Refresh` 为已知语义名 |

> 结构化错误码 `errorCode` 断言随独立批次落地后，在 `AssertActionResult` 内补充。

## 模板产物

### basic

```
<dir>/
├── plugin.json        # 清单：entries:read 权限 + 条目右键菜单贡献
├── main.go            # Plugin / 动作 / Invoke
├── main_test.go       # conformance.Run + 断言 helper
├── go.mod             # require SDK + testify；联调时写本地 replace（见下节）
├── go.sum             # 从本机 SDK 复制
├── README.md
└── .gitignore
```

### sandbox-view

```
<dir>/
├── plugin.json        # 清单：ui:custom 权限 + kind=custom 视图
├── main.go            # Plugin / ViewProvider / UIAssets（embed ui）
├── main_test.go       # conformance.Run
├── go.mod
├── go.sum             # 从本机 SDK 复制
├── README.md
├── .gitignore
└── ui/
    └── index.html    # 沙箱页面：引入 bridge.js，krss.onInit 接收宿主上下文
```

## SDK 定位与本地 replace

SDK 尚未发布到 Go 代理时，`init` 生成的插件无法通过 `go get` 解析 SDK。脚手架与 `test` 包装会自动定位本机 SDK 目录并写入本地 `replace`：

- 定位优先级：环境变量 `KRSS_SDK_PATH`（一旦设置即严格生效，指向无效目录视为定位失败，不再回退）→ 当前工作目录向上逐级查找 → 可执行文件位置向上逐级查找；
- `init` 定位到 SDK 后，在产物 `go.mod` 写入 `replace github.com/kue02/krss/sdk => <本机 sdk 绝对路径>`，并把 SDK 的 `go.sum` 复制进产物目录；路径在脚手架运行时解析注入，模板文本里不写死绝对机器路径；
- `test` 在跑 `go test ./...` 前会检查产物 `go.mod`：缺 replace / go.sum 时按同一规则补齐，再执行 `go mod tidy` 对齐间接依赖；
- 定位不到 SDK 时不改动产物，交给 `go test` 按已发布版本 / 作者手写配置解析。

### 独立发布插件前

生成的 replace 只服务本机联调。插件对外发版前：

1. 删除 `go.mod` 里的本地 `replace` 行及其上方注释；
2. 执行 `go mod tidy`（或在已发布 SDK 版本上 `go get github.com/kue02/krss/sdk@vX.Y.Z`）；
3. 确认 `go test ./...` 干净通过后再打包。
