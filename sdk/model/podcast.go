package model

import "time"

// PodcastProgress 单集播客的收听进度（issue #13，迁移 49）。
// 每个条目最多一行：Position 为已听到的秒数，Duration 为音频总时长（秒，0 表示未知）。
type PodcastProgress struct {
	EntryID   int64
	Position  float64
	Duration  float64
	UpdatedAt time.Time
}

// PodcastTranscriptSource 是 RSS <podcast:transcript> 声明的一条字幕来源（Podcasting 2.0）。
// 同一个单集可能同时提供 VTT/SRT/JSON 或不同语言，入库时全部保留，拉取时按格式优先级选择。
type PodcastTranscriptSource struct {
	URL      string `json:"url"`
	Type     string `json:"type"`
	Language string `json:"language,omitempty"`
	Rel      string `json:"rel,omitempty"`
}

// PodcastTranscriptSegment 是归一化后的字幕句：时间单位秒，Text 为纯文本。
type PodcastTranscriptSegment struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Text    string  `json:"text"`
	Speaker string  `json:"speaker,omitempty"`
}

// PodcastTranscript 是已就绪的字幕（来自订阅源或语音识别生成）。
// 同一单集可同时保留 feed 与 generated 两版（主键 entry_id + source）。
type PodcastTranscript struct {
	EntryID   int64                      `json:"entryId"`
	Source    string                     `json:"source"`
	Format    string                     `json:"format"`
	Language  string                     `json:"language"`
	Text      string                     `json:"text"`
	Segments  []PodcastTranscriptSegment `json:"segments"`
	Model     string                     `json:"model,omitempty"`
	Provider  string                     `json:"provider,omitempty"`
	UpdatedAt time.Time                  `json:"updatedAt"`
}

// PodcastTranscriptJob 是一次尚未成功的字幕任务（下载 feed 字幕 / 云端 ASR / 本地 ASR）。
// 成功完成后任务行删除；失败行保留，供前端展示原因与重试；服务重启时把 processing 标为 failed。
// Token 仅用于服务端协程隔离：取消后旧协程不能改写新任务的进度/结果。
type PodcastTranscriptJob struct {
	EntryID   int64     `json:"entryId"`
	Status    string    `json:"status"` // processing / failed / cancelled
	Engine    string    `json:"engine"` // feed / cloud / local
	Step      string    `json:"step"`
	Progress  int       `json:"progress"`
	Error     string    `json:"error,omitempty"`
	Language  string    `json:"language,omitempty"`
	Model     string    `json:"model,omitempty"`
	Provider  string    `json:"provider,omitempty"`
	Token     string    `json:"-"`
	StartedAt time.Time `json:"startedAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// PodcastTranscriptTranslation 是一版已保存的逐句字幕译文。
// Segments 与对应字幕的 Segments 下标一一对齐；Mode 为 fast（翻译/快速）或 polished（精翻）。
type PodcastTranscriptTranslation struct {
	EntryID    int64     `json:"entryId"`
	Source     string    `json:"source"`
	TargetLang string    `json:"targetLang"`
	Mode       string    `json:"mode"`
	Segments   []string  `json:"segments"`
	Text       string    `json:"text"`
	Provider   string    `json:"provider,omitempty"`
	Model      string    `json:"model,omitempty"`
	Complete   bool      `json:"complete"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// PodcastTranscriptTranslationJob 是一次尚未成功的字幕翻译任务。
type PodcastTranscriptTranslationJob struct {
	EntryID    int64  `json:"entryId"`
	Status     string `json:"status"` // processing / failed / cancelled
	Source     string `json:"source"`
	TargetLang string `json:"targetLang"`
	Mode       string `json:"mode"`
	Step       string `json:"step"`
	Progress   int    `json:"progress"`
	Error      string `json:"error,omitempty"`
	Provider   string `json:"provider,omitempty"`
	Model      string `json:"model,omitempty"`
	// Segments 是任务进行中/失败时已译出的逐句快照（未译为空串），与字幕句下标对齐。
	Segments  []string  `json:"segments,omitempty"`
	Token     string    `json:"-"`
	StartedAt time.Time `json:"startedAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
