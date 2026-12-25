package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rockcookies/clash-rule-cn/internal/config"

	"github.com/rockcookies/clash-rule-cn/internal/manifest"
	"github.com/rockcookies/clash-rule-cn/internal/report"
	"github.com/rockcookies/clash-rule-cn/internal/rule"
	"github.com/rockcookies/clash-rule-cn/internal/validation"
)

// newStageDir 在 out 的同级目录创建全新 staging 目录，保证最终 rename 在
// 同一 filesystem 上完成；out 本身必须不存在（PRD §10.3.2）。
func (e *Engine) newStageDir(outPath string) (string, func(), error) {
	if _, err := os.Lstat(outPath); err == nil {
		return "", nil, fmt.Errorf("output path already exists: %s", outPath)
	} else if !os.IsNotExist(err) {
		return "", nil, fmt.Errorf("stat output path: %w", err)
	}
	parent := filepath.Dir(outPath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", nil, err
	}
	stage, err := os.MkdirTemp(parent, ".crcn-stage-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(stage) }
	if err := os.MkdirAll(filepath.Join(stage, "rules"), 0o755); err != nil {
		cleanup()
		return "", nil, err
	}
	return stage, cleanup, nil
}

// stageSnapshot 将产物、README、manifest 与校验和写入 staging 目录，
// 然后验证闭包。
func (e *Engine) stageSnapshot(stageDir string, finalSets []rule.Set, rep *report.RunReport) (manifest.Manifest, error) {
	var m manifest.Manifest
	m.Schema = manifest.Schema
	m.EngineVersion = e.opts.EngineVersion
	if e.opts.NoCache {
		m.EngineVersion += "+nocache"
	}
	digest, err := e.cfg.Digest()
	if err != nil {
		return m, fmt.Errorf("%w: %w", ErrStageGuard, err)
	}
	m.ConfigDigest = digest

	for _, id := range sortedSourceIDs(e.cfg) {
		for _, f := range rep.Sources {
			if f.SourceID == id {
				m.Sources = append(m.Sources, manifest.SourceRecord{
					ID:          id,
					BlobSHA256:  f.BlobSHA256,
					ValidUnique: f.ValidUnique,
				})
			}
		}
	}

	for _, set := range finalSets {
		rs := e.cfg.Rulesets[set.ID]
		preOpt, optimized := rulesetCounts(rep, set.ID, len(set.Rules))
		m.Rulesets = append(m.Rulesets, manifest.RulesetRecord{
			ID:           set.ID,
			Behavior:     string(set.Behavior),
			Inputs:       inputSourceIDs(rs),
			PreOptUnique: preOpt,
			Optimized:    optimized,
		})
		for _, format := range rs.Outputs {
			c, ok := e.compiler[format]
			if !ok {
				return m, fmt.Errorf("%w: output %s unregistered for ruleset %s", ErrStageGuard, format, set.ID)
			}
			rel := fmt.Sprintf("rules/%s.%s", set.ID, compilerExt(format))
			path := filepath.Join(stageDir, filepath.FromSlash(rel))
			f, err := os.Create(path)
			if err != nil {
				return m, fmt.Errorf("%w: %w", ErrStageWorkspace, err)
			}
			err = c.Compile(context.Background(), set, f)
			closeErr := f.Close()
			if err != nil {
				return m, fmt.Errorf("%w: compile %s: %w", ErrStageGuard, rel, err)
			}
			if closeErr != nil {
				return m, fmt.Errorf("%w: close %s: %w", ErrStageWorkspace, rel, closeErr)
			}
			sha, size, err := hashStageFile(path)
			if err != nil {
				return m, fmt.Errorf("%w: %w", ErrStageWorkspace, err)
			}
			m.Artifacts = append(m.Artifacts, manifest.ArtifactRecord{
				Path: rel, Ruleset: set.ID, Behavior: string(set.Behavior),
				Format: format, SHA256: sha, Bytes: size, Rules: len(set.Rules),
			})
		}
	}

	readme := e.generateReadme(finalSets)
	m.ReadmeSHA256 = manifest.HashBytes(readme)
	if err := writeFile(filepath.Join(stageDir, "README.md"), readme); err != nil {
		return m, fmt.Errorf("%w: %w", ErrStageWorkspace, err)
	}

	if err := m.Finalize(); err != nil {
		return m, fmt.Errorf("%w: %w", ErrStageGuard, err)
	}
	manifestBytes, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, fmt.Errorf("%w: %w", ErrStageGuard, err)
	}
	if err := writeFile(filepath.Join(stageDir, "manifest.json"), manifestBytes); err != nil {
		return m, fmt.Errorf("%w: %w", ErrStageWorkspace, err)
	}
	if err := e.writeSums(stageDir, m, manifestBytes); err != nil {
		return m, fmt.Errorf("%w: %w", ErrStageWorkspace, err)
	}

	if _, err := validation.VerifySnapshot(stageDir); err != nil {
		return m, fmt.Errorf("%w: candidate verification failed: %w", ErrStageGuard, err)
	}
	return m, nil
}

// writeSums 生成 sha256sum 兼容的清单，覆盖除 SHA256SUMS 自身外的全部
// 发布文件。
func (e *Engine) writeSums(stageDir string, m manifest.Manifest, manifestBytes []byte) error {
	type entry struct{ path, sha string }
	entries := []entry{
		{"manifest.json", manifest.HashBytes(manifestBytes)},
		{"README.md", m.ReadmeSHA256},
	}
	for _, art := range m.Artifacts {
		entries = append(entries, entry{art.Path, art.SHA256})
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.path, b.path) })
	var sb strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&sb, "%s  %s\n", e.sha, e.path)
	}
	return writeFile(filepath.Join(stageDir, "SHA256SUMS"), []byte(sb.String()))
}

// writePlainOutputs 为诊断用 build 命令写出原始产物。
func (e *Engine) writePlainOutputs(outPath string, finalSets []rule.Set) error {
	if err := os.MkdirAll(filepath.Join(outPath, "rules"), 0o755); err != nil {
		return err
	}
	for _, set := range finalSets {
		rs := e.cfg.Rulesets[set.ID]
		for _, format := range rs.Outputs {
			c, ok := e.compiler[format]
			if !ok {
				return fmt.Errorf("output %s unregistered", format)
			}
			path := filepath.Join(outPath, "rules", fmt.Sprintf("%s.%s", set.ID, compilerExt(format)))
			f, err := os.Create(path)
			if err != nil {
				return err
			}
			err = c.Compile(context.Background(), set, f)
			closeErr := f.Close()
			if err != nil {
				return fmt.Errorf("compile %s: %w", path, err)
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
	return nil
}

// commitStage 把已验证的 staging 目录 rename 到最终路径。
func commitStage(stageDir, outPath string) error {
	return os.Rename(stageDir, outPath)
}

func inputSourceIDs(rs config.Ruleset) []string {
	ids := make([]string, 0, len(rs.Inputs))
	for _, in := range rs.Inputs {
		ids = append(ids, in.Source)
	}
	return ids
}

// rulesetCounts 读取 processing 阶段记录的前/后条数。
func rulesetCounts(rep *report.RunReport, id string, optimized int) (int, int) {
	for _, c := range rep.Rulesets {
		if c.ID == id {
			return c.PreOptUnique, optimized
		}
	}
	return 0, optimized
}

func compilerExt(format string) string {
	if format == "yaml" {
		return "yaml"
	}
	return "list"
}

func hashStageFile(path string) (string, int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	return manifest.HashBytes(data), int64(len(data)), nil
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}
