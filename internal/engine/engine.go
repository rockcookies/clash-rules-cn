// Package engine 编排规则构建：抓取被引用的远程源、解析、合并去重、过滤、
// 编译，并在全部成功后原子替换输出目录。
package engine

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/samber/oops"
	"golang.org/x/sync/errgroup"

	"github.com/rockcookies/clash-rules-cn/internal/config"
	"github.com/rockcookies/clash-rules-cn/internal/parser"
	"github.com/rockcookies/clash-rules-cn/internal/rule"
	"github.com/rockcookies/clash-rules-cn/internal/source"
)

var ob = oops.In("engine")

const fetchConcurrency = 8

// Options 配置一次构建。
type Options struct {
	OutDir string
}

// Run 抓取被引用的远程源、解析合并编译，并在全部成功后原子替换 OutDir。
func Run(ctx context.Context, cfg *config.Config, opts Options) error {
	if opts.OutDir == "" {
		return ob.Errorf("output directory is required")
	}
	rawItems, err := loadSources(ctx, cfg)
	if err != nil {
		return err
	}
	sets := make([]rule.Set, 0, len(cfg.Rulesets))
	for _, id := range sortedKeys(cfg.Rulesets) {
		set, err := buildRuleset(ctx, id, cfg.Rulesets[id], rawItems)
		if err != nil {
			return err
		}
		slog.InfoContext(ctx, "ruleset built", slog.String("ruleset", id), slog.Int("rules", len(set.Rules)))
		sets = append(sets, set)
	}
	return stageAndCommit(ctx, cfg, sets, opts.OutDir)
}

func loadSources(ctx context.Context, cfg *config.Config) (map[string][]string, error) {
	ids := referencedSources(cfg)
	for _, id := range ids {
		src := cfg.Sources[id]
		if src.URL == "" {
			continue
		}
		if _, ok := parser.Get(src.Parser); !ok {
			return nil, ob.With("source", id).With("parser", src.Parser).Errorf("unknown parser")
		}
	}
	items := make([][]string, len(ids))
	fetcher := source.NewHTTP()
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(fetchConcurrency)
	for i, id := range ids {
		src := cfg.Sources[id]
		g.Go(func() error {
			raw, err := loadSource(ctx, fetcher, id, src)
			if err != nil {
				return err
			}
			items[i] = raw
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(ids))
	for i, id := range ids {
		out[id] = items[i]
	}
	return out, nil
}

func loadSource(ctx context.Context, fetcher *source.HTTPFetcher, id string, src config.Source) ([]string, error) {
	if src.URL == "" {
		return slices.Clone(src.Entries), nil
	}
	p, _ := parser.Get(src.Parser) // 未知 parser 已在 loadSources 预检
	data, err := fetcher.Fetch(ctx, src.URL)
	if err != nil {
		return nil, ob.With("source", id).Wrapf(err, "fetch source")
	}
	raw, err := p(data)
	if err != nil {
		return nil, ob.With("source", id).With("parser", src.Parser).Wrapf(err, "parse source")
	}
	return raw, nil
}

func buildRuleset(ctx context.Context, id string, rs config.Ruleset, rawItems map[string][]string) (rule.Set, error) {
	behavior := rule.Behavior(rs.Behavior)
	var rules []rule.Rule
	for _, srcID := range rs.Sources {
		converted, skipped := parser.Convert(behavior, rawItems[srcID])
		if skipped > 0 {
			slog.WarnContext(ctx, "skipped invalid rules",
				slog.String("ruleset", id),
				slog.String("source", srcID),
				slog.Int("skipped", skipped),
			)
		}
		rules = append(rules, converted...)
	}
	rules = rule.Dedup(rules)
	rules = applyExclude(rules, behavior, rs.Exclude)
	rules = rule.Canonicalize(rules, behavior)
	rule.SortRules(rules, behavior)
	if len(rules) == 0 {
		return rule.Set{}, ob.With("ruleset", id).Errorf("ruleset produced no rules")
	}
	return rule.Set{ID: id, Behavior: behavior, Rules: rules}, nil
}

func applyExclude(rules []rule.Rule, behavior rule.Behavior, patterns []string) []rule.Rule {
	if behavior != rule.Domain || len(patterns) == 0 {
		return rules
	}
	suffixes := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		p = strings.TrimPrefix(p, "+.")
		p = strings.TrimPrefix(p, ".")
		if p != "" {
			suffixes = append(suffixes, p)
		}
	}
	if len(suffixes) == 0 {
		return rules
	}
	out := make([]rule.Rule, 0, len(rules))
	for _, r := range rules {
		if !isExcluded(r.Value, suffixes) {
			out = append(out, r)
		}
	}
	return out
}

func isExcluded(value string, suffixes []string) bool {
	for _, s := range suffixes {
		if value == s || strings.HasSuffix(value, "."+s) {
			return true
		}
	}
	return false
}

func referencedSources(cfg *config.Config) []string {
	seen := make(map[string]struct{})
	for _, rs := range cfg.Rulesets {
		for _, id := range rs.Sources {
			seen[id] = struct{}{}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
