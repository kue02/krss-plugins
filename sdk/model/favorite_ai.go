package model

// FavoriteAITranslation 一条收藏的 AI 译文缓存（按收藏 + 语言）。
// SourceHash 记录译文输入（标题 + 摘要 + 正文纯文本）的哈希；原文变化导致哈希不一致时
// 下次请求重新翻译，避免命中过期译文。
type FavoriteAITranslation struct {
	FavoriteID int64
	Language   string
	SourceHash string
	Title      string
	Summary    string
	Content    string
	UpdatedAt  string
}

// FavoriteAISummary 一条收藏的 AI 摘要缓存（按收藏 + 语言）。
type FavoriteAISummary struct {
	FavoriteID int64
	Language   string
	SourceHash string
	Summary    string
	UpdatedAt  string
}
