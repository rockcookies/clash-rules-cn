package engine

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/rockcookies/clash-rule-cn/internal/manifest"
	"github.com/rockcookies/clash-rule-cn/internal/report"
	"github.com/rockcookies/clash-rule-cn/internal/rule"
	"github.com/rockcookies/clash-rule-cn/internal/source"
	"github.com/rockcookies/clash-rule-cn/internal/validation"
)

// SyncResult 汇总一次 sync 运行。
type SyncResult struct {
	PublishChanged bool
	ReleaseID      string
}

// RunSync 执行完整 pipeline：preflight → baseline → fetch → parse →
// process → compile → verify → diff → stage（PRD §3 顺序）。它从不触碰
// Git。
func (e *Engine) RunSync(ctx context.Context, baselinePath, outPath, reportPath string) (*report.RunReport, SyncResult, error) {
	rep := e.runReport()
	var res SyncResult
	fail := func(err error) (*report.RunReport, SyncResult, error) {
		_, err = e.finishReport(rep, reportPath, err)
		return rep, res, err
	}

	if err := e.Preflight(); err != nil {
		return fail(err)
	}

	baseManifest, isBootstrap, err := e.loadBaseline(baselinePath)
	if err != nil {
		return fail(err)
	}
	if isBootstrap && !e.opts.Bootstrap {
		return fail(fmt.Errorf("%w: baseline is a bootstrap sentinel; rerun with --bootstrap", ErrStageGuard))
	}

	t0 := time.Now()
	resources, fetches, err := e.fetchAll(ctx)
	rep.Sources = fetches
	rep.DurationsMS["fetch"] = msSince(t0)
	if err != nil {
		return fail(err)
	}

	t0 = time.Now()
	sourceSets, err := e.parseAll(resources, rep)
	rep.DurationsMS["parse"] = msSince(t0)
	if err != nil {
		return fail(err)
	}

	t0 = time.Now()
	finalSets, err := e.processAll(sourceSets, rep)
	rep.DurationsMS["process"] = msSince(t0)
	if err != nil {
		return fail(err)
	}

	t0 = time.Now()
	stageDir, cleanup, err := e.newStageDir(outPath)
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrStageWorkspace, err))
	}
	defer cleanup()
	candidate, err := e.stageSnapshot(stageDir, finalSets, rep)
	rep.DurationsMS["stage"] = msSince(t0)
	if err != nil {
		return fail(err)
	}

	rep.PublishChanged = isBootstrap || candidate.ReleaseID != baseManifest.ReleaseID
	if !isBootstrap {
		if err := validation.CheckDelta(baseManifest, candidate, validation.Guardrails{
			MaxDropRatio:   e.cfg.Validation.MaxDropRatio,
			MaxGrowthRatio: e.cfg.Validation.MaxGrowthRatio,
			RejectEmpty:    e.cfg.Validation.RejectEmpty,
		}); err != nil {
			return fail(fmt.Errorf("%w: %w", ErrStageGuard, err))
		}
	}

	t0 = time.Now()
	if err := commitStage(stageDir, outPath); err != nil {
		return fail(fmt.Errorf("%w: %w", ErrStageWorkspace, err))
	}
	rep.DurationsMS["commit"] = msSince(t0)

	res.PublishChanged = rep.PublishChanged
	res.ReleaseID = candidate.ReleaseID
	rep.ReleaseID = candidate.ReleaseID
	_, err = e.finishReport(rep, reportPath, nil)
	return rep, res, err
}

// RunBuild 写出诊断用输出目录（fetch + parse + process + compile），不带
// manifest、基线或 guardrail；它永远不可发布（PRD §11.1 build）。
func (e *Engine) RunBuild(ctx context.Context, outPath, reportPath string) (*report.RunReport, error) {
	rep := e.runReport()
	fail := func(err error) (*report.RunReport, error) {
		_, err = e.finishReport(rep, reportPath, err)
		return rep, err
	}
	if err := e.Preflight(); err != nil {
		return fail(err)
	}
	resources, fetches, err := e.fetchAll(ctx)
	rep.Sources = fetches
	if err != nil {
		return fail(err)
	}
	sourceSets, err := e.parseAll(resources, rep)
	if err != nil {
		return fail(err)
	}
	finalSets, err := e.processAll(sourceSets, rep)
	if err != nil {
		return fail(err)
	}
	if err := e.writePlainOutputs(outPath, finalSets); err != nil {
		return fail(fmt.Errorf("%w: %w", ErrStageWorkspace, err))
	}
	_, err = e.finishReport(rep, reportPath, nil)
	return rep, err
}

func (e *Engine) finishReport(rep *report.RunReport, reportPath string, runErr error) (*report.RunReport, error) {
	if runErr != nil {
		rep.RecordError(runErr.Error())
	}
	if reportPath != "" {
		if err := rep.Save(reportPath); err != nil {
			// 报告写失败不得掩盖运行错误（PRD §10.2）。
			fmt.Fprintf(os.Stderr, "report write failed: %v\n", err)
		}
	}
	return rep, runErr
}

// loadBaseline 把基线分类为 bootstrap sentinel 或已验证快照。
func (e *Engine) loadBaseline(path string) (manifest.Manifest, bool, error) {
	var zero manifest.Manifest
	isBootstrap, err := validation.IsBootstrap(path)
	if err != nil {
		return zero, false, fmt.Errorf("%w: %w", ErrStageGuard, err)
	}
	if isBootstrap {
		return zero, true, nil
	}
	m, err := validation.VerifySnapshot(path)
	if err != nil {
		return zero, false, fmt.Errorf("%w: baseline verification failed: %w", ErrStageGuard, err)
	}
	return m, false, nil
}

// parseAll 把每个已获取 source 解析为 IR，逐 source 执行 guardrail。
func (e *Engine) parseAll(resources map[string]source.Resource, rep *report.RunReport) (map[string]rule.Set, error) {
	sets := make(map[string]rule.Set, len(resources))
	for _, id := range sortedSourceIDs(e.cfg) {
		res, ok := resources[id]
		if !ok {
			continue // fetch 失败；fetchAll 已返回错误
		}
		s := e.cfg.Sources[id]
		p, ok := e.parsers[s.Format]
		if !ok {
			return nil, fmt.Errorf("%w: source %s format %s unregistered", ErrStageConfig, id, s.Format)
		}
		set, stats, err := p.Parse(context.Background(), behaviorOf(s.Behavior), newByteReader(res.Bytes))
		if err != nil {
			return nil, fmt.Errorf("%w: source %s: %w", ErrStageParse, id, err)
		}
		if stats.Invalid > e.cfg.Validation.MaxInvalidRules {
			return nil, fmt.Errorf("%w: source %s has %d invalid rules (budget %d)", ErrStageGuard, id, stats.Invalid, e.cfg.Validation.MaxInvalidRules)
		}
		if stats.UniqueValid < s.MinRules {
			return nil, fmt.Errorf("%w: source %s has %d unique rules below min_rules %d", ErrStageGuard, id, stats.UniqueValid, s.MinRules)
		}
		set.ID = id
		sets[id] = set
		for i := range rep.Sources {
			if rep.Sources[i].SourceID == id {
				rep.Sources[i].ValidUnique = stats.UniqueValid
				rep.Sources[i].Invalid = stats.Invalid
			}
		}
	}
	return sets, nil
}

// processAll 合并输入、应用 processor 并强制 ruleset guardrail。M0 图是
// 星形：inputs 只引用 source。
func (e *Engine) processAll(sourceSets map[string]rule.Set, rep *report.RunReport) ([]rule.Set, error) {
	ids := make([]string, 0, len(e.cfg.Rulesets))
	for id := range e.cfg.Rulesets {
		if e.opts.Ruleset == "" || e.opts.Ruleset == id {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)

	out := make([]rule.Set, 0, len(ids))
	for _, id := range ids {
		rs := e.cfg.Rulesets[id]
		inputs := make([]rule.Set, 0, len(rs.Inputs))
		for _, in := range rs.Inputs {
			set, ok := sourceSets[in.Source]
			if !ok {
				return nil, fmt.Errorf("%w: ruleset %s source %s missing", ErrStageGuard, id, in.Source)
			}
			inputs = append(inputs, set)
		}
		merged := mergeInputs(id, behaviorOf(rs.Behavior), inputs)
		preOpt := len(rule.Dedup(merged.Rules))
		if preOpt < rs.MinRules {
			return nil, fmt.Errorf("%w: ruleset %s has %d unique rules below min_rules %d", ErrStageGuard, id, preOpt, rs.MinRules)
		}
		final, err := e.runProcessors(merged, rs.Processors)
		if err != nil {
			return nil, fmt.Errorf("%w: ruleset %s: %w", ErrStageGuard, id, err)
		}
		sortForOutput(&final)
		if len(final.Rules) == 0 {
			return nil, fmt.Errorf("%w: ruleset %s produced no rules", ErrStageGuard, id)
		}
		out = append(out, final)
		rep.Rulesets = append(rep.Rulesets, report.RulesetCount{ID: id, PreOptUnique: preOpt, Optimized: len(final.Rules)})
	}
	return out, nil
}

func msSince(t time.Time) int64 { return time.Since(t).Milliseconds() }

// RunFetch 只执行 preflight 与 fetch 阶段，缓存原始 blob；失败不产出
// 任何 artifact（PRD §11.1 fetch）。
func (e *Engine) RunFetch(ctx context.Context, reportPath string) (*report.RunReport, error) {
	rep := e.runReport()
	if err := e.Preflight(); err != nil {
		_, err = e.finishReport(rep, reportPath, err)
		return rep, err
	}
	_, fetches, err := e.fetchAll(ctx)
	rep.Sources = fetches
	if err != nil {
		_, err = e.finishReport(rep, reportPath, err)
		return rep, err
	}
	_, err = e.finishReport(rep, reportPath, nil)
	return rep, err
}
