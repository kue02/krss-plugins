package plugin

// 宿主主题库访问（插件 token 域）：
//
//	GET    /api/plugins/:id/host/themes        列出主题库条目（theme:read）
//	GET    /api/plugins/:id/host/themes/:tid   读取单条主题详情（theme:read）
//	DELETE /api/plugins/:id/host/themes/:tid   删除一条导入主题（theme.write）
//
// 内置主题（light / stone / leaf / dark / nord-dark）不在主题库条目内，也不可经此删除；
// 删除语义与宿主既有「只删导入主题」一致。返回的 ID 一律用字符串。

// HostTheme 主题库条目概要。
type HostTheme struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Mode    string `json:"mode,omitempty"`
	Builtin bool   `json:"builtin"`
}

// HostThemeDetail 主题详情：概要 + 原始主题对象（宿主不解释其内部字段，原样透传）。
type HostThemeDetail struct {
	HostTheme
	Detail map[string]any `json:"detail,omitempty"`
}

// HostThemesResponse 主题库列表出参。
type HostThemesResponse struct {
	Themes []HostTheme `json:"themes"`
}
