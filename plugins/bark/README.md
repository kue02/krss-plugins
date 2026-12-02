# bark

Bark 推送插件（官方）。把订阅条目推送到手机。

- 动作 `notify`：规则命中后发送；界面右键菜单也可手动推送（三种贡献位）。
- 设置：`url`（全局推送地址，secret）。规则里填地址优先，留空走这里。
- 出网用默认 `http.Client`；错误信息里的目标地址会打码（只留 host、抹掉设备 key）。

源码与本体内置轨同源（`extractHost` 从 `backend/pkg/network` 精简内联，去掉宿主内部依赖）。
