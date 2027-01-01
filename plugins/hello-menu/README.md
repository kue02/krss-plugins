# hello-menu

「打个招呼」——官方最小示例插件，用于演示外部插件的清单、动作与右键菜单贡献怎么写。

- 在条目右键菜单增加一项「打个招呼」（`entry.contextMenu`，单选条目）。
- 点击后返回一条包含当前条目 ID 的提示，不修改任何数据。
- 仅申请 `entries:read` 权限，不联网、无设置页。

> 该插件在 `plugin.json` 中标记 `"publish": false`，不会进入插件商店清单，只作为开发示例留在仓库里。

## 兼容性

- 插件 SDK：`0.1.8`
- 最低宿主：`1.5.0-dev.1`

## 开发

```bash
cd plugins/hello-menu
go test ./...
```
