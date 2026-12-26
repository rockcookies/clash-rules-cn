// Package config 加载根目录 providers.yaml：远程源与内联自定义规则统一声明。
package config

import (
	"os"

	"github.com/samber/oops"
	"go.yaml.in/yaml/v3"
)

var ob = oops.In("config")

// Source 声明一个上游输入：http url（可选 parser）或内联 entries。
type Source struct {
	URL     string   `yaml:"url"`
	Parser  string   `yaml:"parser"`
	Entries []string `yaml:"entries"`
}

// Ruleset 声明一个发布的 provider 集合。
type Ruleset struct {
	Behavior string   `yaml:"behavior"`
	Sources  []string `yaml:"sources"`
	Exclude  []string `yaml:"exclude"`
	Outputs  []string `yaml:"outputs"`
}

// Config 是完整解码后的构建配置。
type Config struct {
	Sources  map[string]Source  `yaml:"sources"`
	Rulesets map[string]Ruleset `yaml:"rulesets"`
}

// Load 读取配置并做最小校验；未知字段被忽略。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ob.With("path", path).Wrapf(err, "read config")
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, ob.With("path", path).Wrapf(err, "decode config yaml")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Validate 只拦住常见手误：空配置、非法 behavior、未知源引用、非法输出格式。
func (c *Config) Validate() error {
	if len(c.Sources) == 0 {
		return ob.Errorf("config has no sources")
	}
	if len(c.Rulesets) == 0 {
		return ob.Errorf("config has no rulesets")
	}
	for id, src := range c.Sources {
		if src.URL != "" && src.Parser == "" {
			return ob.With("source", id).Errorf("url source requires explicit parser")
		}
	}
	for id, rs := range c.Rulesets {
		switch rs.Behavior {
		case "domain", "ipcidr", "classical":
		default:
			return ob.With("ruleset", id).With("behavior", rs.Behavior).Errorf("unsupported behavior")
		}
		if len(rs.Sources) == 0 {
			return ob.With("ruleset", id).Errorf("ruleset has no sources")
		}
		for _, ref := range rs.Sources {
			if _, ok := c.Sources[ref]; !ok {
				return ob.With("ruleset", id).With("source", ref).Errorf("unknown source reference")
			}
		}
		if len(rs.Outputs) == 0 {
			if rs.Behavior == "classical" {
				rs.Outputs = []string{"yaml"}
			} else {
				rs.Outputs = []string{"yaml", "text", "mrs"}
			}
			c.Rulesets[id] = rs
			continue
		}
		for _, out := range rs.Outputs {
			switch out {
			case "yaml", "text":
			case "mrs":
				if rs.Behavior == "classical" {
					return ob.With("ruleset", id).With("output", out).Errorf("mrs output unsupported for classical behavior")
				}
			default:
				return ob.With("ruleset", id).With("output", out).Errorf("unsupported output format")
			}
		}
	}
	return nil
}
