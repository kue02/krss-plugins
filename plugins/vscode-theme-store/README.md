# VS Code 主题商店（vscode-theme-store）

从 VS Code Marketplace 的 Themes 类目里搜索配色主题扩展，把选中的配色导入 Krss 主题库。

## 能力与权限

| 项 | 值 |
| --- | --- |
| 权限 | `network`、`theme.write` |
| 代抓域名 | `marketplace.visualstudio.com`、`gallerycdn.vsassets.io` |
| 入口 | 设置 → 外观 → 「从 VS Code 商店导入主题」 |

- 插件自己不发网络请求：出网一律走宿主代抓（能力词 + 逐域名授权 + 私网拒绝 + 限速 + 审计）。
- 插件不写宿主的主题库：导入只回 `kind:"hostEffects"`，由宿主执行器（`theme.write`）解析主题 JSON、落库、弹提示。
- 只导入配色，不含语法高亮；依赖 `include` 的主题不导入。

## 宿主要求

需要支持区域贡献（`areas`）与 `theme.write` 宿主效果的 Krss 版本（版本号随宿主发版后补上）。

## 开发

    cd plugins/vscode-theme-store
    go test ./...

仓库根目录打包四平台：

    ./scripts/build.sh vscode-theme-store

源码与 Krss 仓库 `backend/cmd/plugins/vscode-theme-store` 同源；本目录按插件仓库的约定，把进程入口与逻辑放在同一个 `package main` 里。
