# {{.ID}} —— {{.Name}}

由 `krss-plugin init --kind sandbox-view` 生成的沙箱自绘视图插件：视图页面在 `ui/` 目录，
经 SDK 内嵌 `bridge.js` 与宿主 postMessage 通信。

## 文件

| 文件 | 作用 |
| --- | --- |
| `main.go` | 插件本体：`Meta()` 身份、`Views()` 注册 custom 视图、`UIAssets()` 暴露界面资源 |
| `plugin.json` | 磁盘清单：身份、入口、`ui:custom` 权限、视图声明（宿主只信这份文件） |
| `ui/index.html` | 沙箱页面：引入 `bridge.js`，`krss.onInit` 接收宿主上下文 |
| `main_test.go` | SDK 契约自检（`conformance`） |
| `go.mod` | require SDK + testify；本机联调时自动写入本地 replace 指向 Krss 仓 `sdk/` |
| `go.sum` | 从本机 SDK 复制 |

## 本地开发

1. **SDK 解析**：`krss-plugin init` 已把本机 Krss 仓 `sdk/` 目录写进 `go.mod` 的本地 `replace`
   （定位顺序：环境变量 `KRSS_SDK_PATH` → 当前目录向上查找）。

2. **跑契约自检**：

   ```bash
   go test ./...
   ```

3. **编译打包**：

   ```bash
   go build -o {{.Entrypoint}} .
   zip -r {{.ID}}.zip plugin.json {{.Entrypoint}} ui/
   ```

4. **安装**：Krss → 设置 → 插件 →「添加插件」，选中 zip。

> 独立发版前：删掉 `go.mod` 里的本地 `replace` 行及其注释，执行 `go mod tidy`，再打包。

> 沙箱页面的完整 bridge API（data / entries / navigate / toast / confirm 等）见
> Krss 仓 `docs/plugins/ui.md` 的「bridge v2 API」一节。
