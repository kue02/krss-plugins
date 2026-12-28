package miniflux

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// dataStore 插件自有数据通道；生产实现是 *sdk.Data（宿主 plugin_data 表），测试注入 fake。
// 只用于缓存图标元数据（签名 + 内容指纹），不存大图标字节。
type dataStore interface {
	Get(ctx context.Context, collection, key string) (string, bool, error)
	Put(ctx context.Context, collection, key, value string) error
	Delete(ctx context.Context, collection, key string) error
}

// iconCollection 图标元数据所在的 collection；key = 远端订阅 id。
const iconCollection = "feed-icons"

// maxIconBytes 图标解码后大小上限：与宿主校验口径一致（≤2MiB）。
const maxIconBytes = 2 << 20

// iconMeta 缓存的图标元数据：sig 是远端引用签名，hash 是图标字节的内容指纹。
type iconMeta struct {
	Sig  string `json:"sig"`
	Hash string `json:"hash"`
}

// iconSignature 由 Miniflux 图标引用构建稳定签名；无图标时返回空串。
func iconSignature(icon *feedIcon) string {
	if icon == nil || icon.IconID <= 0 {
		return ""
	}
	return fmt.Sprintf("%d:%s", icon.IconID, icon.ExternalIconID)
}

// enrichIcons 在携带 Feeds 的那一页（首轮 init / 增量第一页）补齐图标契约字段。
// 单个图标请求/解析失败吞掉继续，绝不让整轮 Pull 失败；Data 读写失败也不阻断同步。
func (p *Plugin) enrichIcons(ctx context.Context, client *Client, syncFeeds []plugin.SyncFeed, raw []feed, iconHashes map[string]string) {
	for i, f := range raw {
		sig := iconSignature(f.Icon)
		key := strconv.FormatInt(f.ID, 10)
		if sig == "" {
			// 远端无图标 / 图标被移除：清掉缓存，IconHash 留空，宿主回落 favicon 兜底。
			if ds := p.dataStore(); ds != nil {
				_ = ds.Delete(ctx, iconCollection, key)
			}
			continue
		}

		cached := p.readIconMeta(ctx, key)
		hostHash := strings.TrimSpace(iconHashes[key])
		// 需要重拉的条件：缓存无记录 / 远端签名变了 / 宿主持有指纹与缓存不一致（清缓存、换库等）。
		needFetch := cached == nil || cached.Sig != sig || hostHash != cached.Hash
		if !needFetch {
			syncFeeds[i].IconHash = cached.Hash
			continue
		}

		resp, err := client.FeedIcon(ctx, f.ID)
		if err != nil || resp == nil {
			p.fallbackOldIcon(syncFeeds[i:i+1], cached)
			continue
		}
		mime := strings.TrimSpace(resp.MimeType)
		rawB64 := stripDataPrefix(resp.Data)
		if !strings.HasPrefix(mime, "image/") || rawB64 == "" {
			p.fallbackOldIcon(syncFeeds[i:i+1], cached)
			continue
		}
		// 先按 base64 长度粗筛超大图，避免先解码再拒。
		if len(rawB64)*3/4 > maxIconBytes {
			p.fallbackOldIcon(syncFeeds[i:i+1], cached)
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(rawB64)
		if err != nil || len(decoded) == 0 || len(decoded) > maxIconBytes {
			p.fallbackOldIcon(syncFeeds[i:i+1], cached)
			continue
		}

		sum := sha256.Sum256(decoded)
		hash := fmt.Sprintf("%x", sum[:8]) // 前 8 字节 = 16 位 hex
		p.writeIconMeta(ctx, key, iconMeta{Sig: sig, Hash: hash})
		syncFeeds[i].IconHash = hash
		syncFeeds[i].IconMimeType = mime
		syncFeeds[i].IconData = base64.StdEncoding.EncodeToString(decoded)
	}
}

// fallbackOldIcon 图标获取/校验失败时：此前成功过就回填旧指纹（不带 data，宿主保留现有远端图标）；
// 首次失败则留空，缓存不记成功签名，下一轮重试。
func (p *Plugin) fallbackOldIcon(feed []plugin.SyncFeed, cached *iconMeta) {
	if cached != nil && cached.Hash != "" {
		feed[0].IconHash = cached.Hash
	}
}

// dataStore 取实例注入的数据通道；缺省回落包级共享通道（装配期 Configure 注入）。
func (p *Plugin) dataStore() dataStore {
	if p.data != nil {
		return p.data
	}
	return sharedData
}

// readIconMeta 读缓存；任何错误 / 缺记录 / 坏 JSON 都按「无缓存」处理，不阻断同步。
func (p *Plugin) readIconMeta(ctx context.Context, key string) *iconMeta {
	ds := p.dataStore()
	if ds == nil {
		return nil
	}
	val, ok, err := ds.Get(ctx, iconCollection, key)
	if err != nil || !ok || strings.TrimSpace(val) == "" {
		return nil
	}
	var meta iconMeta
	if err := json.Unmarshal([]byte(val), &meta); err != nil || meta.Hash == "" {
		return nil
	}
	return &meta
}

// writeIconMeta 写缓存；写失败静默忽略，下一轮重新拉取即可。
func (p *Plugin) writeIconMeta(ctx context.Context, key string, meta iconMeta) {
	ds := p.dataStore()
	if ds == nil {
		return
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return
	}
	_ = ds.Put(ctx, iconCollection, key, string(raw))
}

// stripDataPrefix 去掉 Miniflux 图标 data 里可能带的 "<mime>;base64," 或 data: 前缀。
func stripDataPrefix(data string) string {
	data = strings.TrimSpace(data)
	if idx := strings.Index(data, ";base64,"); idx >= 0 {
		data = strings.TrimSpace(data[idx+len(";base64,"):])
	}
	data = strings.TrimPrefix(data, "data:")
	return strings.TrimSpace(data)
}
