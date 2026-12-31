package plugin

import (
	"context"
	"encoding/json"
	"fmt"
)

// 收藏来源能力自动派发：实现 FavoriteSourceProvider 的插件由 NewCapabilityHost 自动登记
// favorites.sync（读类 op）与 favorites.write（写类 op）两个能力 handler，插件作者无需手写
// CapabilityProvider。失败一律写 payload.error（结构化 FavoriteError），Go error 恒为 nil。
//
//   favorites.sync  op: pull | scopes | scope_page | content | refresh_public_account | fetch_public_account
//   favorites.write op: remove | parse_public_account

// favoriteCapabilityPayload 两类能力共用的入参载荷。
type favoriteCapabilityPayload struct {
	Op        string                    `json:"op"`
	SourceID  string                    `json:"sourceId,omitempty"`
	AccountID string                    `json:"accountId,omitempty"`
	Cursor    string                    `json:"cursor,omitempty"`
	ScopeKey  string                    `json:"scopeKey,omitempty"`
	Meta      string                    `json:"meta,omitempty"`
	ItemID    string                    `json:"itemId,omitempty"`
	URL       string                    `json:"url,omitempty"`
	Input     string                    `json:"input,omitempty"`
	Label     string                    `json:"label,omitempty"`
	Account   *FavoritePublicAccountSpec `json:"account,omitempty"`
	Ref       *FavoriteRef              `json:"ref,omitempty"`
}

// favoriteErrorPayload 能力载荷里的结构化错误对象。
type favoriteErrorPayload struct {
	Error *FavoriteError `json:"error,omitempty"`
}

// favoriteResult 成功出参。
func favoriteResult(v any) CapabilityResult {
	raw, _ := json.Marshal(v)
	return CapabilityResult{Payload: raw}
}

// favoriteErrorResult 失败出参：{"error":{code,message,retryAfterSeconds}}。
func favoriteErrorResult(err error) CapabilityResult {
	fe := AsFavoriteError(err)
	raw, _ := json.Marshal(favoriteErrorPayload{Error: fe})
	return CapabilityResult{Payload: raw}
}

// favoriteListPayload pull / fetch_public_account 出参。
type favoriteListPayload struct {
	Items      []FavoriteItem `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
	Done       bool           `json:"done"`
	Truncated  bool           `json:"truncated,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
}

func normalizeFavoriteItems(items []FavoriteItem) []FavoriteItem {
	if items == nil {
		return []FavoriteItem{}
	}
	return items
}

// favoriteSyncCapabilityHandler 把 FavoriteSourceProvider 包成 favorites.sync 能力实现。
func favoriteSyncCapabilityHandler(provider FavoriteSourceProvider) CapabilityHandler {
	return func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
		var payload favoriteCapabilityPayload
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &payload); err != nil {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorites.sync 载荷解析失败: "+err.Error(), 0)), nil
			}
		}
		switch payload.Op {
		case "pull":
			list, err := provider.PullFavorites(ctx, FavoritePullRequest{SourceID: payload.SourceID, AccountID: payload.AccountID, Cursor: payload.Cursor})
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			return favoriteResult(favoriteListPayload{
				Items: normalizeFavoriteItems(list.Items), NextCursor: list.NextCursor, Done: list.Done,
				Truncated: list.Truncated, Warnings: list.Warnings,
			}), nil
		case "scopes":
			sp, ok := provider.(FavoriteScopeProvider)
			if !ok {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorite source 不支持范围分页（未实现 FavoriteScopeProvider）", 0)), nil
			}
			out, err := sp.FavoriteScopes(ctx, FavoriteScopeRequest{SourceID: payload.SourceID, AccountID: payload.AccountID})
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			if out.Scopes == nil {
				out.Scopes = []FavoriteScopeDesc{}
			}
			return favoriteResult(out), nil
		case "scope_page":
			sp, ok := provider.(FavoriteScopeProvider)
			if !ok {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorite source 不支持范围分页（未实现 FavoriteScopeProvider）", 0)), nil
			}
			page, err := sp.PullFavoriteScope(ctx, FavoriteScopePullRequest{
				SourceID: payload.SourceID, AccountID: payload.AccountID, ScopeKey: payload.ScopeKey, Cursor: payload.Cursor, Meta: payload.Meta,
			})
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			page.Items = normalizeFavoriteItems(page.Items)
			return favoriteResult(page), nil
		case "content":
			cp, ok := provider.(FavoriteContentProvider)
			if !ok {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorite source 不支持正文解析（未实现 FavoriteContentProvider）", 0)), nil
			}
			content, err := cp.ResolveFavoriteContent(ctx, FavoriteContentRequest{
				SourceID: payload.SourceID, AccountID: payload.AccountID, ItemID: payload.ItemID, URL: payload.URL,
			})
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			return favoriteResult(content), nil
		case "refresh_public_account":
			pp, ok := provider.(FavoritePublicAccountProvider)
			if !ok {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorite source 不支持公开主页（未实现 FavoritePublicAccountProvider）", 0)), nil
			}
			if payload.Account == nil {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "refresh_public_account 缺少 account", 0)), nil
			}
			account, err := pp.RefreshFavoritePublicAccount(ctx, payload.SourceID, *payload.Account)
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			return favoriteResult(map[string]any{"account": account}), nil
		case "fetch_public_account":
			pp, ok := provider.(FavoritePublicAccountProvider)
			if !ok {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorite source 不支持公开主页（未实现 FavoritePublicAccountProvider）", 0)), nil
			}
			if payload.Account == nil {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "fetch_public_account 缺少 account", 0)), nil
			}
			list, err := pp.FetchFavoritePublicAccount(ctx, payload.SourceID, *payload.Account)
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			return favoriteResult(favoriteListPayload{
				Items: normalizeFavoriteItems(list.Items), NextCursor: list.NextCursor, Done: list.Done,
				Truncated: list.Truncated, Warnings: list.Warnings,
			}), nil
		default:
			return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, fmt.Sprintf("unsupported favorites.sync op: %q", payload.Op), 0)), nil
		}
	}
}

// favoriteWriteCapabilityHandler 把 FavoriteSourceProvider 包成 favorites.write 能力实现。
func favoriteWriteCapabilityHandler(provider FavoriteSourceProvider) CapabilityHandler {
	return func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
		var payload favoriteCapabilityPayload
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &payload); err != nil {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorites.write 载荷解析失败: "+err.Error(), 0)), nil
			}
		}
		switch payload.Op {
		case "remove":
			ref := FavoriteRef{}
			if payload.Ref != nil {
				ref = *payload.Ref
			}
			if ref.SourceID == "" {
				ref.SourceID = payload.SourceID
			}
			if payload.ItemID != "" && ref.ItemID == "" {
				ref.ItemID = payload.ItemID
			}
			if payload.URL != "" && ref.URL == "" {
				ref.URL = payload.URL
			}
			if payload.AccountID != "" && ref.AccountID == "" {
				ref.AccountID = payload.AccountID
			}
			if payload.Meta != "" && ref.Meta == "" {
				ref.Meta = payload.Meta
			}
			if err := provider.RemoveFavorite(ctx, ref.SourceID, ref); err != nil {
				return favoriteErrorResult(err), nil
			}
			return favoriteResult(map[string]any{}), nil
		case "parse_public_account":
			pp, ok := provider.(FavoritePublicAccountProvider)
			if !ok {
				return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, "favorite source 不支持公开主页（未实现 FavoritePublicAccountProvider）", 0)), nil
			}
			account, err := pp.ParseFavoritePublicAccount(ctx, payload.SourceID, payload.Input, payload.Label)
			if err != nil {
				return favoriteErrorResult(err), nil
			}
			return favoriteResult(map[string]any{"account": account}), nil
		default:
			return favoriteErrorResult(NewFavoriteError(FavoriteErrorOther, fmt.Sprintf("unsupported favorites.write op: %q", payload.Op), 0)), nil
		}
	}
}
