# AGENTS.md —— Krss 官方插件仓库规则

发版总规则与 Krss 仓库 `docs/dev/发版规则.md` 保持一致；改插件、提交、发版前先看这里。

## 版本线（禁止串号）

- Krss 本体：`1.x` 稳定/开发版；SDK：`0.1.x`；单个插件：`0.0.1 → 0.0.2 → … → 0.0.9` 依次进位。
- 插件版本只递增有改动的那个插件，不写 `0.1.0`，不跟 Krss / SDK 版本号走，不再整仓批量发版。
- 每个插件独立打 tag `<plugin-id>/v<版本>`，Release 说明取该插件 CHANGELOG 对应版本节。

## 兼容声明（按插件实际需要）

- 不要为了“统一”把旧插件或新插件的 `sdkVersion` / `minHostVersion` 全仓抬高；已发布插件未改代码不改声明。
- 已发布版本的兼容声明不可修改；要改必须递增该插件 `version` 并写新的 CHANGELOG 版本节。
- 新插件 / 未发布版本 `sdkVersion` 跟当前 `SDKVersion`（当前 `0.1.8`）；`minHostVersion` 只写第一个包含所需宿主能力的版本（本批新能力用 `1.5.0-dev.1`，能力完全由 SDK 覆盖时可不写或保持宿主支持的最小值）。
- 宿主 `SDKMinCompatibleVersion` 必须等于已发布官方插件历史最低 `sdkVersion`（当前 `0.1.3`），不能提前抬高；改基线需先评估并处理存量插件兼容。

## 修改前/发版前必跑

```bash
python3 scripts/check-compat.py          # 检查版本格式、兼容窗口、已发布声明不可变、README/CHANGELOG/图标
python3 scripts/check-compat.py --fix    # 自动修复兼容声明字段
python3 scripts/audit_hosts.py --check
```

CI 与插件发布工作流都会跑 `scripts/check-compat.py`；检查不过不发版。

- `publish: true` 的插件必须有 `README.md`、`CHANGELOG.md`（含当前版本节）与 `icon` 指向的图标文件。
- Go 版本以 CI 的 Go 1.25 为准；本机若用更高版本导致 `tailscale` 依赖编译失败，用 `GOTOOLCHAIN=go1.25.5 go test ./...`。
- 改插件后跑该插件 `go test ./... && go build ./...`，再跑 `python3 scripts/check-compat.py`。
- 只 `git add <具体路径>`；提交用 Conventional Commits + 简体中文标题；不发未经用户确认的远程 tag / Release。
