# rsshub

RSSHub 实例适配插件（官方）。

- **抓取失败归类**：订阅指向自建 RSSHub 实例时，把实例错误页里的真实原因翻成人话
  （`rsshub route not found:` / `rsshub upstream error:` / `rsshub unreachable:`）。
- **实例设置**：`base_url`（自有实例地址）、`access_key`（可选，拼进地址的 key 参数）。
- **地址改写 hook**：`url.rewrite` 动作（`result: "urlRewrite"`）。宿主在添加订阅等链路把待提交地址
  通过 `params: { url }` 传给插件，插件按上面的实例配置把 RSSHub 地址换到自有实例，回包
  `kind: "urlRewrite"`、payload `{ url, changed }`；未配置实例 / 不匹配 / 无效地址 / 换了等于没换
  时 `changed: false`、`url: ""`。该动作不要求动作级权限（只读插件自己的设置），也不在设置页渲染按钮。

设置经 SDK 的 `SettingsReceiver` 注入（`sdk.Serve` 自动调用 `ConfigureSettings`），
插件代码用 `plugin.Settings` 读取；宿主对外部插件用裸键，SDK 负责抹平 `plugin.<id>.` 前缀。

源码与本体内置轨同源，纯搬迁；停用本插件 = 回到「只存 HTTP xxx」的老样子。
