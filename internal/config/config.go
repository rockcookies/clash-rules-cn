// Package config 定义声明式构建配置 schema 及其严格加载器。所有结构性
// 问题——未知字段、重复 ID、坏引用、不受支持的输出——必须在此暴露，先于
// 任何网络请求（PRD F01, §4）。
package config

import (
	"time"

	"go.yaml.in/yaml/v3"
)

// Version 是唯一受支持的配置 schema 版本。
const Version = 1

// 资源上限对齐 PRD §12 保护预算；配置可以更低，但绝不允许更高。
const (
	MaxConfigBytes    = 1 << 20
	MaxSources        = 256
	MaxRulesets       = 256
	MaxOutputsPerSet  = 3
	MaxSourceBytesCap = 32 << 20
	MaxTotalBytesCap  = 256 << 20
	MaxDepth          = 32
	MaxNodes          = 65536
)

// Duration 是严格解码的 YAML duration 字符串（`30s`、`168h`）。
type Duration time.Duration

// UnmarshalYAML 实现严格的 duration 解码。
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// Std 返回包装的 time.Duration。
func (d Duration) Std() time.Duration { return time.Duration(d) }

// FetchConfig 约束网络行为（PRD §4.1）。
type FetchConfig struct {
	Concurrency    int      `yaml:"concurrency"`
	PerHost        int      `yaml:"per_host"`
	Timeout        Duration `yaml:"timeout"`
	Retries        int      `yaml:"retries"`
	MaxSourceBytes int64    `yaml:"max_source_bytes"`
	MaxTotalBytes  int64    `yaml:"max_total_bytes"`
	AllowHosts     []string `yaml:"allow_hosts"`
	AllowStale     bool     `yaml:"allow_stale"`
}

// CacheConfig 约束本地缓存增长（PRD §9.1）。
type CacheConfig struct {
	MaxBytes int64    `yaml:"max_bytes"`
	MaxAge   Duration `yaml:"max_age"`
}

// ValidationConfig 携带 guardrail 阈值（PRD §10.1）。
type ValidationConfig struct {
	MaxDropRatio             float64 `yaml:"max_drop_ratio"`
	MaxGrowthRatio           float64 `yaml:"max_growth_ratio"`
	RejectEmpty              bool    `yaml:"reject_empty"`
	MaxInvalidRules          int     `yaml:"max_invalid_rules"`
	DeletionRequiresApproval bool    `yaml:"deletion_requires_approval"`
}

// Source 声明一个上游输入。
type Source struct {
	Kind     string   `yaml:"kind"` // http | local
	URL      string   `yaml:"url,omitempty"`
	Path     string   `yaml:"path,omitempty"`
	Format   string   `yaml:"format"` // yaml | text
	Behavior Behavior `yaml:"behavior"`
	Required bool     `yaml:"required"`
	MinRules int      `yaml:"min_rules"`
}

// Input 精确引用一个 source（M0）；ruleset 组合在 M1 到来。
type Input struct {
	Source  string `yaml:"source,omitempty"`
	Ruleset string `yaml:"ruleset,omitempty"`
}

// Processor 指定一个有序的 IR 变换。
type Processor struct {
	Type string `yaml:"type"`
}

// Ruleset 声明一个发布的 provider 集合。
type Ruleset struct {
	Behavior   Behavior    `yaml:"behavior"`
	Inputs     []Input     `yaml:"inputs"`
	Processors []Processor `yaml:"processors"`
	Outputs    []string    `yaml:"outputs"`
	MinRules   int         `yaml:"min_rules"`
}

// Behavior 镜像 rule.Behavior，保持本包不 import IR；转换发生在 engine。
type Behavior string

// 受支持的 behavior。
const (
	Domain    Behavior = "domain"
	IPCIDR    Behavior = "ipcidr"
	Classical Behavior = "classical"
)

// Config 是完整解码后的构建配置。
type Config struct {
	Version    int                `yaml:"version"`
	Fetch      FetchConfig        `yaml:"fetch"`
	Cache      CacheConfig        `yaml:"cache"`
	Validation ValidationConfig   `yaml:"validation"`
	Sources    map[string]Source  `yaml:"sources"`
	Rulesets   map[string]Ruleset `yaml:"rulesets"`
}
