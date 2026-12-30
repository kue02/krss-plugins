package plugin

import (
	"os"
	"strings"
)

// DataDirEnv 宿主注入的持久数据目录环境变量名。
//
// 外部插件进程启动时宿主会把 KRSS_PLUGIN_DATA_DIR 指向 <dataDir>/plugin-data/<插件 id>/：
//   - 与插件安装目录分离，插件更新（目录归档重装）不会丢；
//   - Darwin seatbelt 沙箱只放行本插件自己的数据目录（其它插件 / 宿主数据仍被拒）；
//   - 卸载插件时宿主在生命周期 uninstall 钩子之后删除该目录。
const DataDirEnv = "KRSS_PLUGIN_DATA_DIR"

// DataDir 返回宿主为当前插件分配的持久数据目录；内置插件或未注入环境变量时返回空串
// （调用方应自行决定是否退回 os.UserCacheDir 等位置）。
func DataDir() string {
	return strings.TrimSpace(os.Getenv(DataDirEnv))
}
