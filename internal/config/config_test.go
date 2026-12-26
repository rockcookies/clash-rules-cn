package config

import (
	"os"
	"path/filepath"
	"slices"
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

func TestValidateDefaultsOutputs(t *testing.T) {
	cfg, err := loadString(t, minimalConfig)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if got, want := cfg.Rulesets["demo"].Outputs, []string{"yaml", "text", "mrs"}; !slices.Equal(got, want) {
		t.Fatalf("domain outputs = %v, want %v", got, want)
	}
	classical := `sources:
  inline:
    entries: ['DOMAIN-SUFFIX,example.com']
rulesets:
  mixed:
    behavior: classical
    sources: [inline]
`
	classicalCfg, err := loadString(t, classical)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if got, want := classicalCfg.Rulesets["mixed"].Outputs, []string{"yaml"}; !slices.Equal(got, want) {
		t.Fatalf("classical outputs = %v, want %v", got, want)
	}
}

func TestValidateAcceptsMrsForDomainAndIPCIDR(t *testing.T) {
	content := `sources:
  inline:
    entries: ['+.example.com', '192.0.2.0/24']
rulesets:
  domains:
    behavior: domain
    sources: [inline]
    outputs: [yaml, text, mrs]
  cidrs:
    behavior: ipcidr
    sources: [inline]
    outputs: [mrs]
`
	cfg, err := loadString(t, content)
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}
	if !slices.Equal(cfg.Rulesets["domains"].Outputs, []string{"yaml", "text", "mrs"}) {
		t.Fatalf("domain outputs = %v", cfg.Rulesets["domains"].Outputs)
	}
	if !slices.Equal(cfg.Rulesets["cidrs"].Outputs, []string{"mrs"}) {
		t.Fatalf("ipcidr outputs = %v", cfg.Rulesets["cidrs"].Outputs)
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
		"invalid behavior":   strings.Replace(minimalConfig, "behavior: domain", "behavior: bogus", 1),
		"empty sources list": strings.Replace(minimalConfig, "sources: [remote, inline]", "sources: []", 1),
		"unknown source ref": strings.Replace(minimalConfig, "sources: [remote, inline]", "sources: [missing]", 1),
		"invalid output":     minimalConfig + "    outputs: [yaml, bogus]\n",
		"classical mrs output": `sources:
  inline:
    entries: ['DOMAIN-SUFFIX,example.com']
rulesets:
  mixed:
    behavior: classical
    sources: [inline]
    outputs: [yaml, mrs]
`,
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
