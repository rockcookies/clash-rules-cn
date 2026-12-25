package config

import (
	"net/url"
	"slices"
)

// Validate 强制 v1 契约：标识符语法、引用完整性、processor 顺序、输出
// 矩阵与 M0 能力限制（PRD §4.1）。
func (c *Config) Validate() error {
	if c.Version != Version {
		return withInvalid(ob.With("version", c.Version).Errorf("unsupported config schema version"))
	}
	if err := c.validateFetch(); err != nil {
		return err
	}
	if err := c.validateCache(); err != nil {
		return err
	}
	if err := c.validateValidation(); err != nil {
		return err
	}
	if len(c.Sources) > MaxSources {
		return withInvalid(ob.Errorf("too many sources"))
	}
	if len(c.Rulesets) > MaxRulesets {
		return withInvalid(ob.Errorf("too many rulesets"))
	}
	for id, s := range c.Sources {
		if !idPattern.MatchString(id) {
			return withInvalid(ob.With("source_id", id).Errorf("invalid source id"))
		}
		if err := validateSource(s); err != nil {
			return err
		}
	}
	for id, rs := range c.Rulesets {
		if !idPattern.MatchString(id) {
			return withInvalid(ob.With("ruleset_id", id).Errorf("invalid ruleset id"))
		}
		if err := c.validateRuleset(id, rs); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) validateFetch() error {
	f := c.Fetch
	switch {
	case f.Concurrency < 1 || f.Concurrency > 64:
		return withInvalid(ob.Errorf("fetch concurrency out of range"))
	case f.PerHost < 1 || f.PerHost > f.Concurrency:
		return withInvalid(ob.Errorf("fetch per_host out of range"))
	case f.Timeout <= 0:
		return withInvalid(ob.Errorf("fetch timeout must be positive"))
	case f.Retries < 0 || f.Retries > 5:
		return withInvalid(ob.Errorf("fetch retries out of range"))
	case f.MaxSourceBytes <= 0 || f.MaxSourceBytes > MaxSourceBytesCap:
		return withInvalid(ob.Errorf("fetch max_source_bytes out of range"))
	case f.MaxTotalBytes < f.MaxSourceBytes || f.MaxTotalBytes > MaxTotalBytesCap:
		return withInvalid(ob.Errorf("fetch max_total_bytes out of range"))
	case f.AllowStale:
		return withInvalid(ob.Errorf("allow_stale is not supported"))
	}
	return nil
}

func (c *Config) validateCache() error {
	if c.Cache.MaxBytes <= 0 || c.Cache.MaxAge <= 0 {
		return withInvalid(ob.Errorf("cache budgets must be positive"))
	}
	return nil
}

func (c *Config) validateValidation() error {
	v := c.Validation
	switch {
	case v.MaxDropRatio < 0 || v.MaxDropRatio > 1:
		return withInvalid(ob.Errorf("validation max_drop_ratio out of range"))
	case v.MaxGrowthRatio < 0 || v.MaxGrowthRatio > 10:
		return withInvalid(ob.Errorf("validation max_growth_ratio out of range"))
	case v.MaxInvalidRules < 0:
		return withInvalid(ob.Errorf("validation max_invalid_rules must be non-negative"))
	}
	return nil
}

func validateSource(s Source) error {
	switch s.Kind {
	case "http":
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return withInvalid(ob.Errorf("http source must use https without userinfo"))
		}
		if p := u.Port(); p != "" && p != "443" {
			return withInvalid(ob.Errorf("http source must use port 443"))
		}
	case "local":
		if s.Path == "" || isUnsafeRelPath(s.Path) {
			return withInvalid(ob.Errorf("local source path must be a safe relative path under local/ or testdata/"))
		}
	default:
		return withInvalid(ob.With("kind", s.Kind).Errorf("unsupported source kind"))
	}
	switch s.Format {
	case "yaml", "text":
	default:
		return withInvalid(ob.With("format", s.Format).Errorf("unsupported source format"))
	}
	if !Behavior(s.Behavior).valid() {
		return withInvalid(ob.With("behavior", string(s.Behavior)).Errorf("unsupported source behavior"))
	}
	if !s.Required {
		// M0 只保留 required source；可选源的降级策略是显式的 M1 决策
		// （PRD §4.1）。
		return withInvalid(ob.Errorf("required=false is not supported"))
	}
	if s.MinRules < 0 {
		return withInvalid(ob.Errorf("source min_rules must be non-negative"))
	}
	return nil
}

func (c *Config) validateRuleset(id string, rs Ruleset) error {
	if !rs.Behavior.valid() {
		return withInvalid(ob.With("ruleset_id", id).Errorf("unsupported ruleset behavior"))
	}
	if len(rs.Inputs) == 0 {
		return withInvalid(ob.With("ruleset_id", id).Errorf("ruleset inputs must not be empty"))
	}
	for _, in := range rs.Inputs {
		switch {
		case in.Source != "" && in.Ruleset != "":
			return withInvalid(ob.With("ruleset_id", id).Errorf("input must reference exactly one of source/ruleset"))
		case in.Ruleset != "":
			return withInvalid(ob.With("ruleset_id", id).Errorf("ruleset inputs are not supported yet"))
		case in.Source == "":
			return withInvalid(ob.With("ruleset_id", id).Errorf("input must reference a source"))
		}
		src, ok := c.Sources[in.Source]
		if !ok {
			return withInvalid(ob.With("ruleset_id", id).With("source_id", in.Source).Errorf("unknown source reference"))
		}
		if src.Behavior != rs.Behavior {
			// M0 只接受同 behavior 输入；跨 behavior 投影会静默改变语义
			// （PRD §4.1）。
			return withInvalid(ob.With("ruleset_id", id).With("source_id", in.Source).Errorf("source behavior does not match ruleset behavior"))
		}
	}
	if err := validateProcessors(id, rs.Processors); err != nil {
		return err
	}
	return validateOutputs(id, rs.Outputs)
}

// validateProcessors 固定 M0 pipeline：normalize 在前（恰好一次），dedup
// 至多一次；其余未实现。
func validateProcessors(id string, procs []Processor) error {
	if len(procs) == 0 || procs[0].Type != "normalize" {
		return withInvalid(ob.With("ruleset_id", id).Errorf("normalize must be the first processor"))
	}
	normalizeCount, dedupCount := 0, 0
	for _, p := range procs {
		switch p.Type {
		case "normalize":
			normalizeCount++
		case "dedup":
			dedupCount++
		case "merge-cidr", "cover-domain", "remove-exact":
			return withInvalid(ob.With("ruleset_id", id).With("processor", p.Type).Errorf("processor not implemented"))
		default:
			return withInvalid(ob.With("ruleset_id", id).With("processor", p.Type).Errorf("unknown processor"))
		}
	}
	if normalizeCount != 1 {
		return withInvalid(ob.With("ruleset_id", id).Errorf("normalize must appear exactly once"))
	}
	if dedupCount > 1 {
		return withInvalid(ob.With("ruleset_id", id).Errorf("dedup must appear at most once"))
	}
	return nil
}

func validateOutputs(id string, outputs []string) error {
	if len(outputs) == 0 || len(outputs) > MaxOutputsPerSet {
		return withInvalid(ob.With("ruleset_id", id).Errorf("outputs count out of range"))
	}
	for _, out := range outputs {
		switch out {
		case "yaml", "text":
		case "mrs":
			return withInvalid(ob.With("ruleset_id", id).Errorf("mrs output is not supported yet"))
		default:
			return withInvalid(ob.With("ruleset_id", id).With("output", out).Errorf("unknown output format"))
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(outputs)))) != len(outputs) {
		return withInvalid(ob.With("ruleset_id", id).Errorf("duplicate output format"))
	}
	return nil
}

func (b Behavior) valid() bool {
	switch b {
	case Domain, IPCIDR, Classical:
		return true
	}
	return false
}

// isUnsafeRelPath 拒绝绝对路径、目录穿越和 Windows 盘符形式。
func isUnsafeRelPath(p string) bool {
	if len(p) == 0 {
		return true
	}
	if p[0] == '/' || p[0] == '\\' || len(p) >= 2 && p[1] == ':' {
		return true
	}
	for _, part := range splitPath(p) {
		if part == ".." || part == "." {
			return true
		}
	}
	return false
}

func splitPath(p string) []string {
	var parts []string
	start := 0
	for i := range len(p) {
		if p[i] == '/' || p[i] == '\\' {
			parts = append(parts, p[start:i])
			start = i + 1
		}
	}
	return append(parts, p[start:])
}
