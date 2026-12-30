# paper-screen

纸感屏幕（官方外部插件）。复刻 [Papiro](https://github.com/jpdominguez/papiro) Screen 面板的色调语义，把整页 Krss 界面调成纸质观感。

- 入口：设置 → 外观「纸感屏幕」；设置 → 插件 → 纸感屏幕 卡片内是同一面板。

## 效果展示

以下均为桌面端 Krss 实际界面（色调强度 100%、纸纹颗粒 35%、压暗 0%；除「自然」强制彩色外均开启灰度）。面板浮在灰度与纸纹之上，色样保持本色；染色与压暗仍会盖到面板，与 Papiro 一致。

### 亚麻 Linen

![亚麻 Linen 效果](docs/screenshots/linen.png)

### 自然 Natural

![自然 Natural 效果](docs/screenshots/natural.png)

### 蜂蜜 Honey

![蜂蜜 Honey 效果](docs/screenshots/honey.png)

### 琥珀 Ember

![琥珀 Ember 效果](docs/screenshots/ember.png)

### 朱红 Red

![朱红 Red 效果](docs/screenshots/red.png)

### 任意色 Color

![任意色 Color 效果](docs/screenshots/color.png)

- 可调项：色调（亚麻 / 自然 / 蜂蜜 / 琥珀 / 朱红 / 任意色）、强度、纸纹颗粒、压暗、灰度；选中「任意色」时额外出现色相滑杆。
- 权限：`ui:custom`（沙箱面板）+ `screen.write`（宿主整页效果 `screen.write`）。
- 兼容性：插件 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`（对应 1.4.9 正式版；需要宿主整页效果 `screen.write`）。
- 界面资源随插件 embed（`internal/paperscreen/ui/`），经宿主 `/api/plugins/paper-screen/ui/` 代理；页面不联网（connect-src 'none'），只用 bridge 与内联资源，不引第三方库 / CDN。
- 灰度最终布尔值由插件算好：自然（Natural）强制彩色，其余色调按用户勾选；宿主持久化在跨设备同步的 UI 设置里，刷新 / 换设备保持。
- 测试：`cd plugins/paper-screen && go test ./...`；纯函数内核 `internal/paperscreen/ui/core.js` 的 Node 单测 `node --test plugins/paper-screen/internal/paperscreen/core.test.cjs`（覆盖 customGains / identifyTone / restoreFromInput / toHostInput 等）。
