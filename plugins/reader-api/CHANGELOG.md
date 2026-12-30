# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2026-12-30

### 新增
- Google Reader API 服务端（`/api/greader.php`、`/reader`）：订阅 / 文件夹、未读计数、条目拉取与搜索、已读 / 未读 / 星标、批量标已读与订阅管理。
- Fever API 服务端（`/api/fever.php`、`/fever`）：feeds / groups / items / unread / saved / mark，与 Google Reader API 各自使用独立凭据。
- 设置页声明式面板：两个协议独立开关、服务器地址 / 用户名 / 密码 / Fever API Key 展示与复制、重新生成密码，首次打开自动生成随机凭据并迁移旧配置。
- 权限：只读 / 写入条目与订阅所需的数据权限 + `api:http`；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。
