package plugin

import "encoding/json"

// 本文件定义 settings.schema 的「作者态」结构（契约 v2 §3.2）。
//
// P0 已在 contribution.go 冻结了归一所需的 SchemaGroup / SchemaAction（只用到 groups[].actions[]）；
// P1 要让宿主把整份 schema 原样下发给前端 SettingsSchemaForm 通用渲染，因此这里补全承载
// 分组视觉（title/description/layout）与分组字段（fields[]）的类型。Go 侧只做序列化透传，
// 不解释渲染语义；唯一被 Go 消费的是 groups[].actions[]（见 SchemaActionsToContributions）。

// SchemaVisibleWhen 字段的条件显示：key 字段的值等于 EQ，或命中 In 之一时可见（v2 §3.2）。
// 与前端 SettingsVisibleWhen 一一对应，由 SettingsSchemaForm 求值。
type SchemaVisibleWhen struct {
	Key string   `json:"key"`
	EQ  string   `json:"eq,omitempty"`
	In  []string `json:"in,omitempty"`
}

// SchemaField settings.schema.groups[].fields[] 的作者态字段声明（v2 §3.2）。
//
// 覆盖 v2 全部字段类型：text / password / url / number / textarea / switch / select /
// radio / credential / action / label / divider。宿主原样透传；显隐、必填、禁用、
// 缺省值等属性都由前端 SettingsSchemaForm 解释。Options 复用 plugin.Option（{value,label}）。
type SchemaField struct {
	Type        string             `json:"type"`
	Key         string             `json:"key"`
	Label       string             `json:"label,omitempty"`
	Help        string             `json:"help,omitempty"`
	Placeholder string             `json:"placeholder,omitempty"`
	Required    bool               `json:"required,omitempty"`
	Disabled    bool               `json:"disabled,omitempty"`
	VisibleWhen *SchemaVisibleWhen `json:"visibleWhen,omitempty"`
	Default     any                `json:"default,omitempty"`
	Options     []Option           `json:"options,omitempty"`
	Secret      bool               `json:"secret,omitempty"`
	Multiline   bool               `json:"multiline,omitempty"`
	Rows        int                `json:"rows,omitempty"`
	Min         *float64           `json:"min,omitempty"`
	Max         *float64           `json:"max,omitempty"`
	Step        *float64           `json:"step,omitempty"`
	Site        string             `json:"site,omitempty"`
	Field       string             `json:"field,omitempty"`
}

// SettingsSchema 插件在 manifest / Meta 的 settings 段声明的原生设置 schema（v2 §3.2）。
// Version 供未来演进；Groups 是唯一必填项。宿主把它挂在 Meta.Settings 上沿
// pluginManifest → AttachManifest → registry → HTTP 目录接口一路透传到前端。
type SettingsSchema struct {
	Version int           `json:"version,omitempty"`
	Groups  []SchemaGroup `json:"groups"`
}

// UnmarshalJSON 兼容 settings 段的两种 JSON 形状（契约 v2 §3.1 与 Meta/HTTP 下发形）：
//
//  1. Meta/HTTP 扁平形： {"version":1,"groups":[...]}
//  2. manifest 设计稿形： {"version":1,"schema":{"version":1,"groups":[...]}}
//
// 只能有一种 UnmarshalJSON，否则 manifest 里嵌套的 schema 层会被丢弃、groups 落空，
// 前端就会 fallback 到 legacy。序列化仍走默认 tag（扁平），保持 Meta/HTTP 输出不变。
func (s *SettingsSchema) UnmarshalJSON(data []byte) error {
	var raw struct {
		Version int             `json:"version"`
		Schema  *SettingsSchema `json:"schema"`
		Groups  []SchemaGroup   `json:"groups"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Schema != nil {
		s.Groups = raw.Schema.Groups
		s.Version = raw.Schema.Version
		if s.Version == 0 {
			s.Version = raw.Version
		}
		return nil
	}
	s.Version = raw.Version
	s.Groups = raw.Groups
	return nil
}

// SchemaSecretKeys 返回 settings.schema 里应掩码字段的完整键（plugin.<id>.<key>，与 SecretKeys 同约定）。
// 判据：字段 secret:true，或类型为 password（密码天然是敏感值）。access_key 这类明文 text 不算。
// 迁移到 schema 后 legacy SettingsSection.Fields[].Type=="secret" 不再存在，靠这里补上掩码识别，
// 否则 bark 的 url 等不会回传 ••••••••。
func SchemaSecretKeys(meta Meta) []string {
	if meta.Settings == nil {
		return nil
	}
	out := make([]string, 0)
	for _, group := range meta.Settings.Groups {
		for _, field := range group.Fields {
			if field.Key == "" {
				continue
			}
			if field.Secret || field.Type == "password" {
				out = append(out, "plugin."+meta.ID+"."+field.Key)
			}
		}
	}
	return out
}
