# rsshub

RSSHub 实例适配插件（官方）。

- **抓取失败归类**：订阅指向自建 RSSHub 实例时，把实例错误页里的真实原因翻成人话
  （`rsshub route not found:` / `rsshub upstream error:` / `rsshub unreachable:`）。
- **实例设置**：`base_url`（自有实例地址）、`access_key`（可选，拼进地址的 key 参数）。

设置经 SDK 的 `SettingsReceiver` 注入（`sdk.Serve` 自动调用 `ConfigureSettings`），
插件代码用 `plugin.Settings` 读取；宿主对外部插件用裸键，SDK 负责抹平 `plugin.<id>.` 前缀。

源码与本体内置轨同源，纯搬迁；停用本插件 = 回到「只存 HTTP xxx」的老样子。
