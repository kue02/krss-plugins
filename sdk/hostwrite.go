// 宿主写操作与凭证读写的 SDK 客户端（K0 · F3）。
//
// 与只读数据 API 同一套插件令牌通道（KRSS_PLUGIN_API / KRSS_PLUGIN_TOKEN / KRSS_PLUGIN_ID），
// 路径落在 /api/plugins/<id>/host/...。每类写操作各自受权限词门禁：
//
//	entries:write  条目状态（已读 / 未读 / 星标）
//	feeds:write    订阅新建 / 修改 / 移动 / 删除
//	folders:write  文件夹新建 / 重命名 / 移动 / 删除
//	filters:write  规则新建 / 修改 / 删除 / 启停
//	credentials    站点凭证字段读写（与前端登录态接口同一凭证层）
//
// 未声明或未授予对应权限时宿主返回 403，包装为 *HostError（NotGranted）；实体不存在返回 404。
package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// hostWrite 通用写请求：method + host 子路径 + JSON body + 可选 query，解析到 out。
func (h *Host) hostWrite(ctx context.Context, method, path string, body any, query url.Values, out any) error {
	if !h.Usable() {
		return fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Krss-Plugin-Token", h.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		reason := strings.TrimSpace(failure.Error)
		if reason == "" {
			reason = strings.TrimSpace(string(raw))
		}
		return &HostError{Op: "host/" + path, Status: resp.StatusCode, Reason: reason}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 站点凭证（credentials）
// ---------------------------------------------------------------------------

// Credentials 读取某声明站点的凭证字段表（需 credentials 权限）。未声明 / 未配置返回空 map。
// 站点必须在 manifest.credentialSites 内，未声明站点宿主返回 403。
func (h *Host) Credentials(ctx context.Context, site string) (map[string]string, error) {
	query := url.Values{}
	if site = strings.TrimSpace(site); site != "" {
		query.Set("site", site)
	}
	var out struct {
		Values map[string]string `json:"values"`
	}
	if err := h.hostWrite(ctx, http.MethodGet, "credentials", nil, query, &out); err != nil {
		return nil, err
	}
	if out.Values == nil {
		out.Values = map[string]string{}
	}
	return out.Values, nil
}

// CredentialAccounts 列某已声明站点的凭证库账号（只读元信息，不含字段明文；需 credentials 权限）。
// 站点必须在 manifest.credentialSites 内，未声明站点宿主返回 403。
func (h *Host) CredentialAccounts(ctx context.Context, site string) ([]plugin.HostCredentialAccount, error) {
	query := url.Values{}
	if site = strings.TrimSpace(site); site != "" {
		query.Set("site", site)
	}
	var out struct {
		Accounts []plugin.HostCredentialAccount `json:"accounts"`
	}
	if err := h.hostWrite(ctx, http.MethodGet, "credentials/accounts", nil, query, &out); err != nil {
		return nil, err
	}
	if out.Accounts == nil {
		out.Accounts = []plugin.HostCredentialAccount{}
	}
	return out.Accounts, nil
}

// CredentialsForAccount 读指定账号的凭证字段（需 credentials 权限）；accountID 为空 = 当前选中/默认账号。
// 账号不存在时宿主返回 404，调用方可回退到 Credentials。
func (h *Host) CredentialsForAccount(ctx context.Context, site, accountID string) (map[string]string, error) {
	query := url.Values{}
	if site = strings.TrimSpace(site); site != "" {
		query.Set("site", site)
	}
	if accountID = strings.TrimSpace(accountID); accountID != "" {
		query.Set("accountId", accountID)
	}
	var out struct {
		Values map[string]string `json:"values"`
	}
	if err := h.hostWrite(ctx, http.MethodGet, "credentials", nil, query, &out); err != nil {
		return nil, err
	}
	if out.Values == nil {
		out.Values = map[string]string{}
	}
	return out.Values, nil
}

// RSSHubConfig 读宿主 RSSHub 实例配置（baseUrl / accessKey；需 credentials 或 favorites.sync + 已声明 network）。
func (h *Host) RSSHubConfig(ctx context.Context) (plugin.RSSHubConfig, error) {
	var out plugin.RSSHubConfig
	if err := h.hostWrite(ctx, http.MethodGet, "rsshub", nil, nil, &out); err != nil {
		return plugin.RSSHubConfig{}, err
	}
	if strings.TrimSpace(out.BaseURL) == "" {
		out.BaseURL = "https://rsshub.app"
	}
	return out, nil
}

// SaveCredentials 写入某声明站点的凭证字段（需 credentials 权限）；空值字段删除。
// 站点必须在 manifest.credentialSites 内，未声明站点宿主返回 403。
func (h *Host) SaveCredentials(ctx context.Context, site string, values map[string]string) error {
	query := url.Values{}
	if site = strings.TrimSpace(site); site != "" {
		query.Set("site", site)
	}
	return h.hostWrite(ctx, http.MethodPut, "credentials", map[string]any{"values": values}, query, nil)
}

// ---------------------------------------------------------------------------
// 条目状态（entries:write）
// ---------------------------------------------------------------------------

// MarkEntryRead 标记条目已读（read=true）/ 未读（read=false）。
func (h *Host) MarkEntryRead(ctx context.Context, entryID string, read bool) error {
	return h.hostWrite(ctx, http.MethodPost, "entries/"+url.PathEscape(entryID)+"/read",
		map[string]any{"read": read}, nil, nil)
}

// MarkEntryStarred 标记条目星标（starred=true）/ 取消星标（starred=false）。
func (h *Host) MarkEntryStarred(ctx context.Context, entryID string, starred bool) error {
	return h.hostWrite(ctx, http.MethodPost, "entries/"+url.PathEscape(entryID)+"/starred",
		map[string]any{"starred": starred}, nil, nil)
}

// UpdateEntriesState 批量修改条目已读 / 星标状态（需 entries:write）。
// ids 去重后 1..500 个正整数；read / starred 至少一个非空；缺失 ID 忽略。
// 返回 updated = 请求去重后的条目数量。
func (h *Host) UpdateEntriesState(ctx context.Context, in plugin.HostEntryStateUpdate) (plugin.HostEntryStateResult, error) {
	var out plugin.HostEntryStateResult
	err := h.hostWrite(ctx, http.MethodPost, "entries/state", in, nil, &out)
	return out, err
}

// MarkAllRead 按范围把未读标为已读（需 entries:write）。
// feedId / folderId 不能同时给；均为空 = 全部订阅；before 为可选 RFC3339 时间上界。
func (h *Host) MarkAllRead(ctx context.Context, in plugin.HostMarkAllReadRequest) error {
	return h.hostWrite(ctx, http.MethodPost, "entries/mark-all-read", in, nil, nil)
}

// ---------------------------------------------------------------------------
// 订阅（feeds:write）
// ---------------------------------------------------------------------------

// CreateFeed 新建订阅，返回创建后的订阅展示字段。
func (h *Host) CreateFeed(ctx context.Context, in plugin.HostFeedInput) (plugin.HostFeed, error) {
	var out plugin.HostFeed
	err := h.hostWrite(ctx, http.MethodPost, "feeds", in, nil, &out)
	return out, err
}

// UpdateFeed 修改订阅；nil 字段不修改。
func (h *Host) UpdateFeed(ctx context.Context, id string, in plugin.HostFeedUpdate) error {
	return h.hostWrite(ctx, http.MethodPut, "feeds/"+url.PathEscape(id), in, nil, nil)
}

// MoveFeed 把订阅移动到指定文件夹；folderID 为空 = 移到根目录。
func (h *Host) MoveFeed(ctx context.Context, id, folderID string) error {
	return h.hostWrite(ctx, http.MethodPost, "feeds/"+url.PathEscape(id)+"/move",
		map[string]any{"folderId": strings.TrimSpace(folderID)}, nil, nil)
}

// DeleteFeed 删除订阅。
func (h *Host) DeleteFeed(ctx context.Context, id string) error {
	return h.hostWrite(ctx, http.MethodDelete, "feeds/"+url.PathEscape(id), nil, nil, nil)
}

// ---------------------------------------------------------------------------
// 文件夹（folders:write）
// ---------------------------------------------------------------------------

// CreateFolder 新建文件夹，返回创建后的文件夹展示字段。
func (h *Host) CreateFolder(ctx context.Context, in plugin.HostFolderInput) (plugin.HostFolder, error) {
	var out plugin.HostFolder
	err := h.hostWrite(ctx, http.MethodPost, "folders", in, nil, &out)
	return out, err
}

// UpdateFolder 修改文件夹；nil 字段不修改。
func (h *Host) UpdateFolder(ctx context.Context, id string, in plugin.HostFolderUpdate) error {
	return h.hostWrite(ctx, http.MethodPut, "folders/"+url.PathEscape(id), in, nil, nil)
}

// MoveFolder 把文件夹移动到指定父文件夹；parentID 为空 = 移到根目录。
func (h *Host) MoveFolder(ctx context.Context, id, parentID string) error {
	return h.hostWrite(ctx, http.MethodPost, "folders/"+url.PathEscape(id)+"/move",
		map[string]any{"parentId": strings.TrimSpace(parentID)}, nil, nil)
}

// DeleteFolder 删除文件夹。
func (h *Host) DeleteFolder(ctx context.Context, id string) error {
	return h.hostWrite(ctx, http.MethodDelete, "folders/"+url.PathEscape(id), nil, nil, nil)
}

// ---------------------------------------------------------------------------
// 过滤规则（filters:write）
// ---------------------------------------------------------------------------

// CreateFilter 新建规则 / 智能视图，返回创建后的规则展示字段。
func (h *Host) CreateFilter(ctx context.Context, in plugin.HostFilterInput) (plugin.HostFilter, error) {
	var out plugin.HostFilter
	err := h.hostWrite(ctx, http.MethodPost, "filters", in, nil, &out)
	return out, err
}

// UpdateFilter 修改规则。
func (h *Host) UpdateFilter(ctx context.Context, id string, in plugin.HostFilterInput) error {
	return h.hostWrite(ctx, http.MethodPut, "filters/"+url.PathEscape(id), in, nil, nil)
}

// ToggleFilter 启停规则。
func (h *Host) ToggleFilter(ctx context.Context, id string, enabled bool) error {
	return h.hostWrite(ctx, http.MethodPost, "filters/"+url.PathEscape(id)+"/toggle",
		map[string]any{"enabled": enabled}, nil, nil)
}

// DeleteFilter 删除规则；revert=true 时撤销该规则已施加到条目上的动作。
func (h *Host) DeleteFilter(ctx context.Context, id string, revert bool) error {
	query := url.Values{}
	query.Set("revert", "false")
	if revert {
		query.Set("revert", "true")
	}
	return h.hostWrite(ctx, http.MethodDelete, "filters/"+url.PathEscape(id), nil, query, nil)
}
