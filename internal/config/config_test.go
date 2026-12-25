package config

import (
	"strings"
	"testing"
)

func validConfigYAML() string {
	return `
version: 1
fetch:
  concurrency: 2
  per_host: 1
  timeout: 5s
  retries: 0
  max_source_bytes: 1048576
  max_total_bytes: 4194304
  allow_hosts: []
  allow_stale: false
cache:
  max_bytes: 16777216
  max_age: 24h
validation:
  max_drop_ratio: 0.20
  max_growth_ratio: 1.00
  reject_empty: true
  max_invalid_rules: 0
  deletion_requires_approval: true
sources:
  fixture-domains:
    kind: local
    path: testdata/fixture/domains.yaml
    format: yaml
    behavior: domain
    required: true
    min_rules: 1
rulesets:
  test-domains:
    behavior: domain
    inputs: [{source: fixture-domains}]
    processors: [{type: normalize}, {type: dedup}]
    outputs: [yaml, text]
    min_rules: 1
`
}

func decodeStr(t *testing.T, content string) (Config, error) {
	t.Helper()
	return Decode(strings.NewReader(content))
}

func TestDecodeValid(t *testing.T) {
	cfg, err := decodeStr(t, validConfigYAML())
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if cfg.Version != 1 || len(cfg.Sources) != 1 || len(cfg.Rulesets) != 1 {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.Fetch.Timeout.Std() == 0 {
		t.Fatal("timeout duration not decoded")
	}
}

func TestDecodeDeterministicDigest(t *testing.T) {
	a, err := decodeStr(t, validConfigYAML())
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	b, err := decodeStr(t, validConfigYAML())
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	da, _ := a.Digest()
	db, _ := b.Digest()
	if da == "" || da != db {
		t.Fatalf("digests differ: %s vs %s", da, db)
	}
}

func TestDecodeRejections(t *testing.T) {
	mutations := map[string]string{
		"unknown field":       strings.Replace(validConfigYAML(), "allow_stale: false", "allow_stale: false\n  unknown_key: 1", 1),
		"version":             strings.Replace(validConfigYAML(), "version: 1", "version: 2", 1),
		"stale allowed":       strings.Replace(validConfigYAML(), "allow_stale: false", "allow_stale: true", 1),
		"bad id":              strings.Replace(validConfigYAML(), "fixture-domains:", "Fixture.Domains:", 1),
		"bad id ruleset":      strings.Replace(validConfigYAML(), "test-domains:", "test_domains:", 1),
		"required false":      strings.Replace(validConfigYAML(), "required: true", "required: false", 1),
		"mrs output":          strings.Replace(validConfigYAML(), "outputs: [yaml, text]", "outputs: [yaml, text, mrs]", 1),
		"unknown processor":   strings.Replace(validConfigYAML(), "{type: normalize}", "{type: minify}", 1),
		"normalize not first": strings.Replace(validConfigYAML(), "processors: [{type: normalize}, {type: dedup}]", "processors: [{type: dedup}, {type: normalize}]", 1),
		"merge-cidr":          strings.Replace(validConfigYAML(), "processors: [{type: normalize}, {type: dedup}]", "processors: [{type: normalize}, {type: dedup}, {type: merge-cidr}]", 1),
		"unknown source ref":  strings.Replace(validConfigYAML(), "{source: fixture-domains}", "{source: missing}", 1),
		"http url":            strings.Replace(validConfigYAML(), "path: testdata/fixture/domains.yaml", "url: http://raw.githubusercontent.com/x/y", 1),
		"userinfo url":        strings.Replace(validConfigYAML(), "path: testdata/fixture/domains.yaml", "url: https://user:pass@raw.githubusercontent.com/x/y", 1),
		"path traversal":      strings.Replace(validConfigYAML(), "path: testdata/fixture/domains.yaml", "path: ../secret.yaml", 1),
		"absolute path":       strings.Replace(validConfigYAML(), "path: testdata/fixture/domains.yaml", "path: C:/secret.yaml", 1),
		"ruleset input":       strings.Replace(validConfigYAML(), "{source: fixture-domains}", "{ruleset: test-domains}", 1),
		"two documents":       validConfigYAML() + "---\nversion: 1\n",
		"alias":               strings.Replace(validConfigYAML(), "inputs: [{source: fixture-domains}]", "inputs: &i [{source: fixture-domains}]\n    extra: *i", 1),
		"empty inputs":        strings.Replace(validConfigYAML(), "inputs: [{source: fixture-domains}]", "inputs: []", 1),
		"no outputs":          strings.Replace(validConfigYAML(), "outputs: [yaml, text]", "outputs: []", 1),
	}
	for name, mutated := range mutations {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeStr(t, mutated); err == nil {
				t.Fatalf("%s accepted", name)
			}
		})
	}
}

func TestDecodeDuplicateSourceKey(t *testing.T) {
	content := strings.Replace(validConfigYAML(),
		"fixture-domains:", "fixture-domains: {kind: local, path: testdata/fixture/a.yaml, format: yaml, behavior: domain, required: true, min_rules: 1}\n  fixture-domains:", 1)
	if _, err := decodeStr(t, content); err == nil {
		t.Fatal("duplicate source key accepted")
	}
}

func TestDecodeBehaviorMismatch(t *testing.T) {
	content := strings.Replace(validConfigYAML(), "behavior: domain\n    inputs: [{source: fixture-domains}]", "behavior: ipcidr\n    inputs: [{source: fixture-domains}]", 1)
	if _, err := decodeStr(t, content); err == nil {
		t.Fatal("behavior mismatch accepted")
	}
}

func FuzzParseConfig(f *testing.F) {
	f.Add(validConfigYAML())
	f.Add("version: 1\n")
	f.Add("version: 1\nsources: {a: {kind: bogus}}\n")
	f.Add("{[]: }\n")
	f.Add("version: !!binary aaa=\n")
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = Decode(strings.NewReader(s))
	})
}
