package readerapi

import (
	"context"
	"strconv"
	"strings"
)

// Fever 协议的 ID 必须是 JavaScript 安全整数（≤ 2^53-1），而 Krss 的 Snowflake ID
// 为 63 位（41 位毫秒时间戳 + 10 位节点 + 12 位序号），直接作为 JSON number 会丢精度，
// 且超过 Fluent Reader 首轮 max_id=Number.MAX_SAFE_INTEGER 导致拉不到任何条目。
//
// 单实例部署节点号固定，因此 Fever 侧把 63 位 ID 压缩为 53 位：
//
//	compact = (timestamp << 12) | sequence   （丢弃 10 位节点号，保序且唯一）
//
// 反向恢复时补回该实体类型首个持久化的节点号。前提是单实例自托管、节点号恒定：若同一 kind 出现
// 多个不同 node（多实例共用插件数据或节点号漂移），同 timestamp+sequence 会碰撞并统一反解到首个
// node，当前不支持；改动部署拓扑前需知悉。测试/非 Snowflake 的小 ID（< 2^22）原样透传。
const (
	feverIDKindEntry  = "entry"
	feverIDKindFeed   = "feed"
	feverIDKindFolder = "folder"

	feverMaxSafeID          int64 = 9007199254740991 // 2^53 - 1
	snowflakeTimestampShift       = 22
	snowflakeNodeShift            = 12
	snowflakeNodeMask       int64 = 0x3ff
	snowflakeSeqMask        int64 = 0xfff

	collectionFeverMeta = "reader-api-fever"
	keyFeverNodePrefix  = "node-"
)

func compactFeverID(hostID int64) int64 {
	if hostID <= 0 {
		return 0
	}
	if hostID < 1<<snowflakeTimestampShift {
		return hostID
	}
	timestamp := hostID >> snowflakeTimestampShift
	sequence := hostID & snowflakeSeqMask
	return (timestamp << 12) | sequence
}

// rememberFeverNode 记录某种实体 Snowflake ID 使用的节点号（持久化，重启后仍能反解）。
func (p *Plugin) rememberFeverNode(ctx context.Context, kind string, hostID int64) {
	if hostID < 1<<snowflakeTimestampShift {
		return
	}
	node := (hostID >> snowflakeNodeShift) & snowflakeNodeMask
	p.idMu.Lock()
	if p.feverNodes == nil {
		p.feverNodes = map[string]int64{}
	}
	_, known := p.feverNodes[kind]
	if !known {
		p.feverNodes[kind] = node
	}
	p.idMu.Unlock()
	if known || p.store == nil {
		return
	}
	_ = p.store.Put(ctx, collectionFeverMeta, keyFeverNodePrefix+kind, strconv.FormatInt(node, 10))
}

func (p *Plugin) feverNode(ctx context.Context, kind string) int64 {
	p.idMu.Lock()
	if p.feverNodes != nil {
		if node, ok := p.feverNodes[kind]; ok {
			p.idMu.Unlock()
			return node
		}
	}
	p.idMu.Unlock()
	if p.store != nil {
		if raw, ok, err := p.store.Get(ctx, collectionFeverMeta, keyFeverNodePrefix+kind); err == nil && ok {
			if node, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && node >= 0 && node <= snowflakeNodeMask {
				p.idMu.Lock()
				if p.feverNodes == nil {
					p.feverNodes = map[string]int64{}
				}
				p.feverNodes[kind] = node
				p.idMu.Unlock()
				return node
			}
		}
	}
	return 0
}

// feverIDA 把宿主 ID 转成 Fever 对外 ID（≤ 2^53-1，保持时间顺序）。
func (p *Plugin) feverIDA(ctx context.Context, kind string, hostID int64) int64 {
	p.rememberFeverNode(ctx, kind, hostID)
	return compactFeverID(hostID)
}

// feverHostID 把客户端回传的 Fever ID 还原成宿主 ID。
func (p *Plugin) feverHostID(ctx context.Context, kind string, compactID int64) int64 {
	if compactID <= 0 {
		return 0
	}
	if compactID < 1<<snowflakeTimestampShift {
		return compactID
	}
	node := p.feverNode(ctx, kind)
	timestamp := compactID >> 12
	sequence := compactID & snowflakeSeqMask
	return (timestamp << snowflakeTimestampShift) | (node << snowflakeNodeShift) | sequence
}
