// Package manifest 定义发布快照的机器可读身份：canonical JSON、产物哈希
// 与 no-change release id（PRD §10.2）。
package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/samber/oops"
)

var ob = oops.In("manifest")

// Schema 是本 engine 写出的 manifest 版本。
const Schema = 1

// ToolPin 记录用于产出的一个固定版本外部工具。
type ToolPin struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// SourceRecord 观察本次运行的一个上游输入。
type SourceRecord struct {
	ID          string `json:"id"`
	BlobSHA256  string `json:"blob_sha256"`
	ValidUnique int    `json:"valid_unique"`
}

// RulesetRecord 观察一个发布集合。
type RulesetRecord struct {
	ID           string   `json:"id"`
	Behavior     string   `json:"behavior"`
	Inputs       []string `json:"inputs"`
	PreOptUnique int      `json:"pre_opt_unique"`
	Optimized    int      `json:"optimized"`
}

// ArtifactRecord 描述一个发布文件。
type ArtifactRecord struct {
	Path     string `json:"path"`
	Ruleset  string `json:"ruleset"`
	Behavior string `json:"behavior"`
	Format   string `json:"format"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	Rules    int    `json:"rules"`
}

// Manifest 是存储在产物旁的快照描述。
type Manifest struct {
	Schema        int              `json:"schema"`
	ReleaseID     string           `json:"release_id"`
	EngineVersion string           `json:"engine_version"`
	ConfigDigest  string           `json:"config_digest"`
	Sources       []SourceRecord   `json:"sources"`
	Rulesets      []RulesetRecord  `json:"rulesets"`
	Artifacts     []ArtifactRecord `json:"artifacts"`
	ReadmeSHA256  string           `json:"readme_sha256"`
}

// releaseIdentity 参与 ReleaseID 的 hash；manifest 的观察性字段
// （engine version、source blob）不参与，因此公共契约未变化就永不发布
// （PRD §10.2）。
type releaseIdentity struct {
	Schema       int              `json:"schema"`
	Artifacts    []ArtifactRecord `json:"artifacts"`
	ReadmeSHA256 string           `json:"readme_sha256"`
}

func (m *Manifest) identity() releaseIdentity {
	arts := slices.Clone(m.Artifacts)
	slices.SortFunc(arts, func(a, b ArtifactRecord) int {
		return slices.Compare([]string{a.Path, a.Behavior, a.Format, a.SHA256}, []string{b.Path, b.Behavior, b.Format, b.SHA256})
	})
	return releaseIdentity{
		Schema:       m.Schema,
		Artifacts:    arts,
		ReadmeSHA256: m.ReadmeSHA256,
	}
}

// Finalize 确定性排序各记录并计算 ReleaseID。
func (m *Manifest) Finalize() error {
	slices.SortFunc(m.Sources, func(a, b SourceRecord) int { return slices.Compare([]string{a.ID}, []string{b.ID}) })
	slices.SortFunc(m.Rulesets, func(a, b RulesetRecord) int { return slices.Compare([]string{a.ID}, []string{b.ID}) })
	slices.SortFunc(m.Artifacts, func(a, b ArtifactRecord) int { return slices.Compare([]string{a.Path}, []string{b.Path}) })
	b, err := json.Marshal(m.identity())
	if err != nil {
		return ob.Wrapf(err, "marshal release identity")
	}
	h := sha256.Sum256(b)
	m.ReleaseID = hex.EncodeToString(h[:])
	return nil
}

// HashBytes 返回 b 的十六进制 sha256。
func HashBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
