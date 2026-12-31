// Package plugin 内的宿主写操作共享类型。
//
// 这些类型被 SDK 根包（sdk.Host 客户端）与宿主后端共用，字段命名与宿主 API 的 JSON 键一一对应。
// 写操作各自有独立权限词：entries:write / feeds:write / folders:write / filters:write；
// 未声明或未授予对应权限时宿主返回 403，插件进程不会改动任何宿主数据。
package plugin

import "github.com/kue02/krss/sdk/model"

// HostFeedInput 新建订阅入参（feeds:write）。
type HostFeedInput struct {
	URL      string `json:"url"`
	Title    string `json:"title,omitempty"`
	FolderID string `json:"folderId,omitempty"`
	// FeedType 内容类型（article/picture/podcast/video...）；空 = 由宿主按内容猜测。
	FeedType string `json:"feedType,omitempty"`
}

// HostFeedUpdate 修改订阅入参；nil 字段表示不修改。
type HostFeedUpdate struct {
	Title    *string `json:"title,omitempty"`
	FolderID *string `json:"folderId,omitempty"`
	// URL 非 nil 时改订阅地址（目标地址被占用时宿主返回冲突错误）。
	URL *string `json:"url,omitempty"`
}

// HostFolderInput 新建文件夹入参（folders:write）。
type HostFolderInput struct {
	Name     string `json:"name"`
	ParentID string `json:"parentId,omitempty"`
}

// HostFolderUpdate 修改文件夹入参；nil 字段表示不修改。
type HostFolderUpdate struct {
	Name     *string `json:"name,omitempty"`
	ParentID *string `json:"parentId,omitempty"`
}

// HostFilterInput 新建 / 修改过滤规则入参（filters:write）。
// 规则范围与条件/动作口径与宿主既有规则编辑一致；Kind 为 rule（默认）或 view（保存筛选视图）。
type HostFilterInput struct {
	Name         string                  `json:"name"`
	Enabled      *bool                   `json:"enabled,omitempty"`
	Kind         string                  `json:"kind,omitempty"`
	ScopeType    string                  `json:"scopeType,omitempty"`
	ScopeID      string                  `json:"scopeId,omitempty"`
	ScopeIDs     []string                `json:"scopeIds,omitempty"`
	ScopeView    string                  `json:"scopeView,omitempty"`
	ContentTypes []string                `json:"contentTypes,omitempty"`
	Icon         string                  `json:"icon,omitempty"`
	Conditions   []model.FilterCondition `json:"conditions,omitempty"`
	Actions      model.FilterActions     `json:"actions,omitempty"`
}

// HostEntryStateUpdate 批量修改条目已读 / 星标状态（entries:write）。
// IDs 为 1..500 个正整数（字符串化）；Read / Starred 至少一个非空。
type HostEntryStateUpdate struct {
	IDs     []string `json:"ids"`
	Read    *bool    `json:"read,omitempty"`
	Starred *bool    `json:"starred,omitempty"`
}

// HostEntryStateResult 批量状态修改结果：Updated 为请求去重后的条目数量。
type HostEntryStateResult struct {
	Updated int `json:"updated"`
}

// HostMarkAllReadRequest 按范围把未读标为已读（entries:write）。
// FeedID / FolderID 不能同时给；均为空 = 全部订阅。Before 为可选 RFC3339 时间上界。
type HostMarkAllReadRequest struct {
	FeedID   string `json:"feedId,omitempty"`
	FolderID string `json:"folderId,omitempty"`
	Before   string `json:"before,omitempty"`
}

// HostWriteReceipt 一条写操作完成后的回包：返回被改动实体的 id（字符串化）。
type HostWriteReceipt struct {
	ID string `json:"id"`
}

// HostCredentialAccount 凭证库某站点下一个账号的只读元信息（不含字段明文；需 credentials 权限）。
type HostCredentialAccount struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Avatar  string `json:"avatar,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

// RSSHubConfig 宿主 RSSHub 实例配置（baseUrl + accessKey；需 credentials 或 favorites.sync + 已声明 network）。
type RSSHubConfig struct {
	BaseURL   string `json:"baseUrl"`
	AccessKey string `json:"accessKey"`
}
