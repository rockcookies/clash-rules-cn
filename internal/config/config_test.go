package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const minimalConfig = `
sources:
  remote:
    url: https://example.com/rules.txt
    parser: text
  inline:
    entries: ['+.example.com', 'example.org']
rulesets:
  demo:
    behavior: domain
    sources: [remote, inline]
`

func TestLoadNonStrictIgnoresUnknownFields(t *testing.T) {
	content := minimalConfig + "\nextra_top_level: true\n"
	content = strings.Replace(content, "    parser: text", "    parser: text\n    unknown_field: 1", 1)
	cfg, err := loadString(t, content)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if cfg.Sources["remote"].Parser != "text" {
		t.Fatalf("parser = %q", cfg.Sources["remote"].Parser)
	}
	if len(cfg.Sources["inline"].Entries) != 2 {
		t.Fatalf("entries = %v", cfg.Sources["inline"].Entries)
	}
}

func TestValidateDefaultsOutputsToYaml(t *testing.T) {
	cfg, err := loadString(t, minimalConfig)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	got := cfg.Rulesets["demo"].Outputs
	if len(got) != 1 || got[0] != "yaml" {
		t.Fatalf("outputs = %v, want [yaml]", got)
	}
}

func TestValidateErrors(t *testing.T) {
	tests := map[string]string{
		"empty sources": `rulesets:
  demo:
    behavior: domain
    sources: [x]
`,
		"empty rulesets": `sources:
  x:
    entries: ['example.com']
`,
		"invalid behavior":     strings.Replace(minimalConfig, "behavior: domain", "behavior: bogus", 1),
		"empty sources list":   strings.Replace(minimalConfig, "sources: [remote, inline]", "sources: []", 1),
		"unknown source ref":   strings.Replace(minimalConfig, "sources: [remote, inline]", "sources: [missing]", 1),
		"invalid output":       minimalConfig + "    outputs: [yaml, mrs]\n",
		"url source no parser": strings.Replace(minimalConfig, "    parser: text\n", "", 1),
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := loadString(t, content); err == nil {
				t.Fatalf("%s accepted", name)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load("does-not-exist.yaml"); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestLoadInvalidYAML(t *testing.T) {
	if _, err := loadString(t, "sources: [\n"); err == nil {
		t.Fatal("invalid yaml accepted")
	}
}

func loadString(t *testing.T, content string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "providers.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func FuzzParseConfig(f *testing.F) {
	f.Add(minimalConfig)
	f.Add("sources: {}\n")
	f.Add("sources:\n  a:\n    entries: []\nrulesets:\n  r:\n    behavior: domain\n    sources: [a]\n")
	f.Add("{[]: }\n")
	f.Fuzz(func(_ *testing.T, s string) {
		var cfg Config
		if yaml.Unmarshal([]byte(s), &cfg) != nil {
			return
		}
		_ = cfg.Validate()
	})
}
