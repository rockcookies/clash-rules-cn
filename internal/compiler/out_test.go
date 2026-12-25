package compiler

import (
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/rockcookies/clash-rules-cn/internal/parser"
	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

var update = flag.Bool("update", false, "rewrite golden files")

type goldenCase struct {
	name     string
	set      rule.Set
	yamlFile string
	textFile string
}

func goldenCases() []goldenCase {
	return []goldenCase{
		{
			name: "domain",
			set: rule.Set{
				ID:       "cn-direct",
				Behavior: rule.Domain,
				Rules: []rule.Rule{
					{Kind: rule.SuffixDomain, Value: "example.net"},
					{Kind: rule.ExactDomain, Value: "example.org"},
					{Kind: rule.SubdomainOnly, Value: "only-subdomains.example"},
				},
			},
			yamlFile: "domain.yaml",
			textFile: "domain.list",
		},
		{
			name: "ipcidr",
			set: rule.Set{
				ID:       "cn-ip",
				Behavior: rule.IPCIDR,
				Rules: []rule.Rule{
					{Kind: rule.CIDR4, Value: "192.0.2.0/24"},
					{Kind: rule.CIDR6, Value: "2001:db8::/32"},
				},
			},
			yamlFile: "ipcidr.yaml",
			textFile: "ipcidr.list",
		},
		{
			name: "classical",
			set: rule.Set{
				ID:       "mixed",
				Behavior: rule.Classical,
				Rules: []rule.Rule{
					{Kind: rule.DomainKeyword, Value: "ExampleCorp"},
					{Kind: rule.ExactDomain, Value: "api.example.org"},
					{Kind: rule.CIDR4, Value: "192.0.2.0/24", NoResolve: true},
					{Kind: rule.ProcessName, Value: "example.exe"},
				},
			},
			yamlFile: "classical.yaml",
			textFile: "classical.list",
		},
	}
}

func TestGoldenCompile(t *testing.T) {
	for _, tc := range goldenCases() {
		t.Run(tc.name+"/yaml", func(t *testing.T) {
			compileGolden(t, CompileYAML, tc.set, tc.yamlFile)
		})
		t.Run(tc.name+"/text", func(t *testing.T) {
			compileGolden(t, CompileText, tc.set, tc.textFile)
		})
	}
}

func compileGolden(t *testing.T, compile func(context.Context, rule.Set, io.Writer) error, set rule.Set, golden string) {
	t.Helper()
	var buf bytes.Buffer
	if err := compile(t.Context(), set, &buf); err != nil {
		t.Fatalf("Compile error: %v", err)
	}
	path := filepath.Join("testdata", "golden", golden)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run go test -update once): %v", err)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("output differs from golden %s:\n--- got ---\n%s\n--- want ---\n%s", golden, buf.String(), want)
	}
}

func TestCompileDeterministic(t *testing.T) {
	for _, tc := range goldenCases() {
		var a, b bytes.Buffer
		if err := CompileText(t.Context(), tc.set, &a); err != nil {
			t.Fatalf("Compile error: %v", err)
		}
		if err := CompileText(t.Context(), tc.set, &b); err != nil {
			t.Fatalf("Compile error: %v", err)
		}
		if !bytes.Equal(a.Bytes(), b.Bytes()) {
			t.Fatalf("%s: repeated compile is not byte-identical", tc.name)
		}
	}
}

func TestSerializeRuleMismatch(t *testing.T) {
	if _, err := SerializeRule(rule.Domain, rule.Rule{Kind: rule.CIDR4, Value: "192.0.2.0/24"}); err == nil {
		t.Fatal("cidr rule accepted under domain behavior")
	}
	if _, err := SerializeRule(rule.IPCIDR, rule.Rule{Kind: rule.ExactDomain, Value: "example.org"}); err == nil {
		t.Fatal("domain rule accepted under ipcidr behavior")
	}
}

func TestCompileRoundTrip(t *testing.T) {
	for _, tc := range goldenCases() {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := CompileYAML(t.Context(), tc.set, &buf); err != nil {
				t.Fatalf("CompileYAML error: %v", err)
			}
			parse, ok := parser.Get("yaml")
			if !ok {
				t.Fatal("yaml parser missing")
			}
			items, err := parse(buf.Bytes())
			if err != nil {
				t.Fatalf("re-parse error: %v", err)
			}
			got, skipped := parser.Convert(tc.set.Behavior, items)
			if skipped != 0 {
				t.Fatalf("re-parse skipped %d items", skipped)
			}
			if len(got) != len(tc.set.Rules) {
				t.Fatalf("re-parsed %d rules, want %d", len(got), len(tc.set.Rules))
			}
			for i, want := range tc.set.Rules {
				if got[i].Key() != want.Key() {
					t.Fatalf("rule %d = %+v, want %+v", i, got[i], want)
				}
			}
		})
	}
}
