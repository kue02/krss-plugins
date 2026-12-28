package model

import "time"

// EntryAIQuality 一条条目的 AI 质量打分结果（issue #12，迁移 49）。
// quality 0-100；category 分类标签；is_ad/ad_prob 推广软文判定；is_clickbait/clickbait_prob 标题党判定；
// confidence 置信度；model/provider_name 打分所用模型与提供商；details 原始明细 JSON（问题答案 + 理由）。
type EntryAIQuality struct {
	EntryID       int64
	Quality       int
	Category      string
	IsAd          bool
	AdProb        float64
	IsClickbait   bool
	ClickbaitProb float64
	Confidence    float64
	Model         string
	ProviderName  string
	Details       string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
