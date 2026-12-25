package compiler

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/rockcookies/clash-rule-cn/internal/parser"
	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

func newTextParse() parser.Parser { return parser.NewText() }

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
			compileGolden(t, NewYAML(), tc.set, tc.yamlFile)
		})
		t.Run(tc.name+"/text", func(t *testing.T) {
			compileGolden(t, NewText(), tc.set, tc.textFile)
		})
	}
}

func compileGolden(t *testing.T, c Compiler, set rule.Set, golden string) {
	t.Helper()
	var buf bytes.Buffer
	if err := c.Compile(t.Context(), set, &buf); err != nil {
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
		c := NewText()
		var a, b bytes.Buffer
		if err := c.Compile(t.Context(), tc.set, &a); err != nil {
			t.Fatalf("Compile error: %v", err)
		}
		if err := c.Compile(t.Context(), tc.set, &b); err != nil {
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

func TestSerializeRuleRoundTrip(t *testing.T) {
	// 经 parser 往返：serialize → parse 之后，classical（保序）输出必须
	// 得到相同的语义 key。
	set := rule.Set{
		ID:       "mixed",
		Behavior: rule.Classical,
		Rules: []rule.Rule{
			{Kind: rule.ExactDomain, Value: "api.example.org"},
			{Kind: rule.CIDR4, Value: "192.0.2.0/24", NoResolve: true},
			{Kind: rule.DomainKeyword, Value: "ExampleCorp"},
		},
	}
	var buf bytes.Buffer
	if err := NewText().Compile(t.Context(), set, &buf); err != nil {
		t.Fatalf("Compile error: %v", err)
	}
	got, _, err := newTextParse().Parse(t.Context(), rule.Classical, &buf)
	if err != nil {
		t.Fatalf("re-parse error: %v", err)
	}
	if len(got.Rules) != len(set.Rules) {
		t.Fatalf("re-parsed %d rules, want %d", len(got.Rules), len(set.Rules))
	}
	for i, want := range set.Rules {
		if got.Rules[i].Key() != want.Key() {
			t.Fatalf("rule %d = %+v, want %+v", i, got.Rules[i], want)
		}
	}
}
