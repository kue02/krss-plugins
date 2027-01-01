# {{.ID}} —— {{.Name}}

由 `krss-plugin init` 生成的最小外部插件：条目右键菜单里多一项「{{.Name}}」。

## 文件

| 文件 | 作用 |
| --- | --- |
| `main.go` | 插件本体：`Meta()` 身份、`Actions()` 动作、`Contributions()` 界面挂点、`Invoke` 回调 |
| `plugin.json` | 磁盘清单：身份、入口、权限、兼容声明（宿主只信这份文件） |
| `main_test.go` | SDK 契约自检（`conformance`）与动作断言 helper，`go test ./...` 跑通才算合规 |
| `go.mod` | require SDK + testify；本机联调时自动写入本地 replace 指向 Krss 仓 `sdk/` |
| `go.sum` | 从本机 SDK 复制 |

## 本地开发

1. **SDK 解析**：`krss-plugin init` 已把本机 Krss 仓 `sdk/` 目录写进 `go.mod` 的本地 `replace`
   （定位顺序：环境变量 `KRSS_SDK_PATH` → 当前目录向上查找）。想改 SDK 即时生效无需额外配置。

2. **跑契约自检**：

   ```bash
   go test ./...
   ```

3. **编译打包**：

   ```bash
   go build -o {{.Entrypoint}} .
   zip -r {{.ID}}.zip plugin.json {{.Entrypoint}}
   ```

4. **安装**：Krss → 设置 → 插件 →「添加插件」，选中 zip。

> 独立发版前：删掉 `go.mod` 里的本地 `replace` 行及其注释，执行 `go mod tidy`，再打包。
