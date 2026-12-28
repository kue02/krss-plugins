package model

import "time"

// EntryAIDecision 一条条目的阅读判定结果（阅读判定层 v1，迁移 50）。
//
// Want：0..1，4 档 score 的概率加权位置 Σ p_i·i/(n-1)；
// SkipProb：0..1，命中画像「不想看」的 noul 概率；
// Confidence：两次答案里有值的那个置信度；
// Model：判定所用模型；
// ProfileHash：画像 SHA-256 前 16 位，用于判断判定是否过期；
// DecidedAt：判定时间；
// Topic：命中画像 interests 拆出的主题原文（迁移 54；none/越界/仅 0–1 条时为空串）。
type EntryAIDecision struct {
	EntryID     int64
	Want        float64
	SkipProb    float64
	Confidence  float64
	Model       string
	ProfileHash string
	Topic       string
	DecidedAt   time.Time
}
