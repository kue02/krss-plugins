# Nowledge Mem（外部记忆）

把本机 [Nowledge Mem](https://mem.nowledge.co/) 的当前工作记忆（Focus Areas / Briefing）与最近记忆，作为 Krss 的外部记忆 Provider（`memory.context`）接入推荐排序。

- **只读**：不调用 Mem 的写入接口，不把记忆内容写回 Krss 画像 / 偏好 / 约束。
- **默认地址**：`http://127.0.0.1:14242`（Nowledge Mem 本机服务默认端口）；云端或鉴权实例可在插件设置里改服务地址并填 API Key。
- **工作方式**：宿主在推荐时为选中的 memory Provider 取一批只读记忆条目，按标题 / 摘要 / 标签做确定性词项匹配，只给相关条目小幅情境加分并在推荐理由里标注 `Nowledge Mem`；未连接 / 超时 / 报错时静默降级。
- **依赖权限**：`memory.context`（作为外部记忆通道）、`local.network`（macOS 沙箱下允许直连本机回环服务）。
- **使用步骤**：安装并启用本插件 → 在插件页授权上述权限 → 填写连接设置并点「测试连接」→ 打开设置 → 高级 → 外部记忆 Provider 选择「Nowledge Mem」。
