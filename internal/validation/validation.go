// Package validation 验证快照闭包，并在已发布基线与候选之间执行 delta
// guardrail（PRD §10）。
package validation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/samber/oops"

	"github.com/rockcookies/clash-rule-cn/internal/manifest"
)

var ob = oops.In("validation")

// ErrRejected 标记一次 guardrail 拒绝（CLI 退出码 4）。
var ErrRejected = errors.New("validation rejected")

// BootstrapSentinel 是 bootstrap 分支唯一允许的内容。
const BootstrapSentinel = "clash-rule-cn-bootstrap-v1\n"

// BootstrapFile 是 sentinel 文件名。
const BootstrapFile = ".bootstrap"

// isRulesetIDChar 报告 c 是否属于 ruleset id 字符集。
func isRulesetIDChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
}

// artifactPattern 是固定的发布布局：rules/<id>.(yaml|list)。
func isArtifactPath(p string) bool {
	if !strings.HasPrefix(p, "rules/") {
		return false
	}
	rest := strings.TrimPrefix(p, "rules/")
	dot := strings.LastIndexByte(rest, '.')
	if dot <= 0 {
		return false
	}
	id, ext := rest[:dot], rest[dot+1:]
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i := range len(id) {
		if !isRulesetIDChar(id[i]) {
			return false
		}
	}
	if i0 := id[0]; i0 >= '0' && i0 <= '9' || i0 == '-' {
		return false
	}
	return ext == "yaml" || ext == "list"
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// IsBootstrap 报告 dir 是否为预初始化的 sentinel 树。
func IsBootstrap(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, ob.Wrapf(err, "read baseline")
	}
	if len(entries) == 0 {
		return false, ob.Errorf("baseline is empty")
	}
	if len(entries) != 1 || entries[0].Name() != BootstrapFile {
		return false, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, BootstrapFile))
	if err != nil {
		return false, ob.Wrapf(err, "read bootstrap sentinel")
	}
	if string(data) != BootstrapSentinel {
		return false, ob.Errorf("bootstrap sentinel content mismatch")
	}
	return true, nil
}

// LoadManifest 解码一份 manifest 文档。
func LoadManifest(path string) (manifest.Manifest, error) {
	var m manifest.Manifest
	data, err := os.ReadFile(path)
	if err != nil {
		return m, ob.Wrapf(err, "read manifest")
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, ob.Wrapf(err, "decode manifest")
	}
	if m.Schema != manifest.Schema {
		return m, ob.With("schema", m.Schema).Errorf("unsupported manifest schema")
	}
	return m, nil
}

// VerifySnapshot 检查候选或已发布快照目录的完整闭包（PRD §10.3.3）：
// manifest 身份、文件哈希、校验和清单与布局。
func VerifySnapshot(dir string) (manifest.Manifest, error) {
	var zero manifest.Manifest
	if err := checkNoLinksOrExec(dir); err != nil {
		return zero, err
	}
	m, err := LoadManifest(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return zero, err
	}
	// 重算 release 身份；不一致说明 manifest 被篡改或出自陌生 engine。
	want := m
	if err := want.Finalize(); err != nil {
		return zero, err
	}
	if want.ReleaseID != m.ReleaseID {
		return zero, ob.Errorf("manifest release id mismatch")
	}

	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		return zero, ob.Wrapf(err, "read README")
	}
	if manifest.HashBytes(readme) != m.ReadmeSHA256 {
		return zero, ob.Errorf("README hash mismatch")
	}

	seen := map[string]struct{}{}
	for _, art := range m.Artifacts {
		if !isArtifactPath(art.Path) {
			return zero, ob.With("path", art.Path).Errorf("artifact outside allowed layout")
		}
		sha, size, err := hashFile(filepath.Join(dir, filepath.FromSlash(art.Path)))
		if err != nil {
			return zero, ob.With("path", art.Path).Wrapf(err, "read artifact")
		}
		if sha != art.SHA256 || size != art.Bytes {
			return zero, ob.With("path", art.Path).Errorf("artifact hash mismatch")
		}
		seen[art.Path] = struct{}{}
	}

	if err := verifySums(dir, m, seen); err != nil {
		return zero, err
	}
	if err := verifyClosure(dir, seen); err != nil {
		return zero, err
	}
	return m, nil
}

// verifySums 检查 SHA256SUMS 恰好覆盖全部发布文件。
func verifySums(dir string, m manifest.Manifest, artifacts map[string]struct{}) error {
	data, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return ob.Wrapf(err, "read SHA256SUMS")
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	want := map[string]string{
		"manifest.json": manifest.HashBytes(mustRead(filepath.Join(dir, "manifest.json"))),
		"README.md":     m.ReadmeSHA256,
	}
	for p := range artifacts {
		sha, _, err := hashFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			return ob.With("path", p).Wrapf(err, "hash artifact")
		}
		want[p] = sha
	}
	if len(lines) != len(want) {
		return ob.With("lines", len(lines)).Errorf("SHA256SUMS line count mismatch")
	}
	got := map[string]string{}
	for _, line := range lines {
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			return ob.Errorf("SHA256SUMS line malformed")
		}
		got[strings.TrimSpace(parts[1])] = parts[0]
	}
	for p, sha := range want {
		g, ok := got[p]
		if !ok {
			return ob.With("path", p).Errorf("SHA256SUMS missing entry")
		}
		if g != sha {
			return ob.With("path", p).Errorf("SHA256SUMS hash mismatch")
		}
	}
	if _, ok := got["SHA256SUMS"]; ok {
		return ob.Errorf("SHA256SUMS must not list itself")
	}
	return nil
}

// verifyClosure 拒绝快照中的意外文件。
func verifyClosure(dir string, artifacts map[string]struct{}) error {
	allowed := map[string]struct{}{
		"manifest.json": {},
		"SHA256SUMS":    {},
		"README.md":     {},
	}
	for p := range artifacts {
		allowed[p] = struct{}{}
	}
	return filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "rules" {
				return ob.With("dir", rel).Errorf("unexpected directory in snapshot")
			}
			return nil
		}
		if _, ok := allowed[rel]; !ok {
			return ob.With("path", rel).Errorf("unexpected file in snapshot")
		}
		return nil
	})
}

// checkNoLinksOrExec 拒绝 symlink、可执行与不规则文件。
func checkNoLinksOrExec(dir string) error {
	return filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return ob.With("path", path).Errorf("symlink in snapshot")
		}
		if !d.Type().IsRegular() && !d.IsDir() {
			return ob.With("path", path).Errorf("irregular file in snapshot")
		}
		if d.Type().IsRegular() && d.Type()&0o111 != 0 {
			return ob.With("path", path).Errorf("executable file in snapshot")
		}
		return nil
	})
}

func mustRead(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err) // 调用方刚成功 hash 过同一文件
	}
	return b
}

// Guardrails 持有来自已校验配置的 delta 检查阈值。
type Guardrails struct {
	MaxDropRatio   float64
	MaxGrowthRatio float64
	RejectEmpty    bool
}

// CheckDelta 在已验证基线 manifest 与候选之间强制 drop/growth guardrail
// （PRD §10.1）。Bootstrap 基线按定义跳过 delta 检查。
func CheckDelta(baseline, candidate manifest.Manifest, g Guardrails) error {
	errs := []error{}
	baseSrc := map[string]manifest.SourceRecord{}
	for _, s := range baseline.Sources {
		baseSrc[s.ID] = s
	}
	for _, c := range candidate.Sources {
		base, ok := baseSrc[c.ID]
		if !ok || base.ValidUnique == 0 {
			continue // 首次见到该 source
		}
		drop := float64(base.ValidUnique-c.ValidUnique) / float64(base.ValidUnique)
		growth := float64(c.ValidUnique-base.ValidUnique) / float64(base.ValidUnique)
		if drop > g.MaxDropRatio {
			errs = append(errs, fmt.Errorf("%w: source %s dropped %.1f%%", ErrRejected, c.ID, drop*100))
		}
		if growth > g.MaxGrowthRatio {
			errs = append(errs, fmt.Errorf("%w: source %s grew %.1f%%", ErrRejected, c.ID, growth*100))
		}
	}
	baseSet := map[string]manifest.RulesetRecord{}
	for _, r := range baseline.Rulesets {
		baseSet[r.ID] = r
	}
	for _, c := range candidate.Rulesets {
		if g.RejectEmpty && c.Optimized == 0 {
			errs = append(errs, fmt.Errorf("%w: ruleset %s is empty", ErrRejected, c.ID))
		}
		delete(baseSet, c.ID)
	}
	if len(baseSet) > 0 {
		ids := make([]string, 0, len(baseSet))
		for id := range baseSet {
			ids = append(ids, id)
		}
		errs = append(errs, fmt.Errorf("%w: rulesets removed: %s", ErrRejected, strings.Join(ids, ",")))
	}
	if len(errs) == 0 {
		return nil
	}
	return ob.Wrapf(errors.Join(errs...), "delta guardrails failed")
}
