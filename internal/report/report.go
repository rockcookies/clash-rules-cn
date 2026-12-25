// Package report 构建机器可读的运行报告。它与发布的快照相互独立：
// 时间戳与观察数据绝不会触发 Git commit（PRD §10.2）。
package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/samber/oops"
)

var ob = oops.In("report")

// SourceFetch 记录一次上游 fetch 的结果。只保留 host——绝不保留凭据、
// 完整 URL 或响应体（PRD §6.3，F11）。
type SourceFetch struct {
	SourceID    string `json:"source_id"`
	Host        string `json:"host"`
	Status      string `json:"status"` // "200" | "304" | "local"
	BlobSHA256  string `json:"blob_sha256"`
	Bytes       int64  `json:"bytes"`
	ValidUnique int    `json:"valid_unique"`
	Invalid     int    `json:"invalid"`
}

// RulesetCount 记录一个合集的规模。
type RulesetCount struct {
	ID           string `json:"id"`
	PreOptUnique int    `json:"pre_opt_unique"`
	Optimized    int    `json:"optimized"`
}

// RunReport 是单次运行的观察文档。
type RunReport struct {
	PublishChanged bool             `json:"publish_changed"`
	CacheDirty     bool             `json:"cache_dirty"`
	ReleaseID      string           `json:"release_id,omitempty"`
	BaselineCommit string           `json:"baseline_commit,omitempty"`
	StartedAt      time.Time        `json:"started_at"`
	DurationsMS    map[string]int64 `json:"durations_ms"`
	Sources        []SourceFetch    `json:"sources"`
	Rulesets       []RulesetCount   `json:"counts"`
	Errors         []string         `json:"errors,omitempty"`
}

// RecordError 追加一行脱敏后的错误。
func (r *RunReport) RecordError(msg string) {
	r.Errors = append(r.Errors, msg)
}

// Save 写出报告 JSON，并创建父目录。
func (r *RunReport) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ob.Wrapf(err, "create report dir")
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return ob.Wrapf(err, "marshal run report")
	}
	return ob.Wrapf(os.WriteFile(path, append(b, '\n'), 0o644), "write run report")
}
