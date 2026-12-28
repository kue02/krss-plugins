package miniflux

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 游标阶段：首轮先拉未读再拉星标；增量先按 changed_at 变更再按发布时间补齐新条目。
const (
	stageInit   = "init"    // 首轮首个调用：拉分类+订阅 + 第一页未读
	stageUnread = "unread"  // 首轮：未读分页中
	stageStar   = "starred" // 首轮：星标分页中
	stageChange = "changed" // 增量：changed_after 分页中
	stageAfter  = "after"   // 增量：after 补齐新发布条目
)

// pullCursor 不透明游标：JSON + base64，宿主只在 Done=true 时持久化。
type pullCursor struct {
	V      int    `json:"v"`
	Since  int64  `json:"since,omitempty"` // 增量轮的基线时间（Unix 秒）；首轮为空
	Stage  string `json:"stage"`
	Offset int    `json:"offset"`
}

// encodeCursor 序列化成不透明字符串。
func encodeCursor(c pullCursor) string {
	raw, _ := json.Marshal(c)
	return base64.StdEncoding.EncodeToString(raw)
}

// decodeCursor 解析游标；空串 = 首轮；损坏的游标直接报错（宿主不推进，下轮重跑）。
func decodeCursor(s string) (pullCursor, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return pullCursor{V: 1, Stage: ""}, nil
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return pullCursor{}, fmt.Errorf("同步游标已损坏，请重新同步")
	}
	var c pullCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return pullCursor{}, fmt.Errorf("同步游标已损坏，请重新同步")
	}
	if c.V == 0 {
		c.V = 1
	}
	return c, nil
}

// sinceWindow 增量基线 = 当前时间 - 24h（重叠 24h 防时钟偏差 / 漏改）。
func sinceWindow(now time.Time) int64 {
	return now.Add(-24 * time.Hour).Unix()
}
