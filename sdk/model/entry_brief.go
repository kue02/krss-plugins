package model

import "time"

// EntryBrief 条目页「一句话摘要」（设计稿 docs/dev/design-条目一句话摘要-v1.md）。
// 独立于正文页 ai_summaries：不区分可读模式，永远基于源内容，形态是一句话。
type EntryBrief struct {
	EntryID   int64
	Language  string
	Brief     string
	Status    string // ready | translating | failed
	Error     string
	Provider  string
	Model     string
	UpdatedAt time.Time
}
