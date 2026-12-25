package parser

import (
	"context"
	"strings"
	"testing"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

func TestYAMLPayload(t *testing.T) {
	content := "payload:\n  - 'Example.ORG'\n  - '+.example.net'\n  - '.only-subdomains.example'\n"
	set, stats, err := parseYAML(t, rule.Domain, content)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if len(set.Rules) != 3 {
		t.Fatalf("got %d rules, want 3", len(set.Rules))
	}
	if set.Rules[0].Origin.Line != 2 {
		t.Fatalf("origin line = %d, want 2", set.Rules[0].Origin.Line)
	}
	if stats.UniqueValid != 3 || stats.TotalLines != 3 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestYAMLQuotedPlusKept(t *testing.T) {
	// `+.x` 必须经 YAML scalar 解析后原样保留。
	set, _, err := parseYAML(t, rule.Domain, "payload:\n  - +.example.net\n")
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if len(set.Rules) != 1 || set.Rules[0].Kind != rule.SuffixDomain {
		t.Fatalf("+. scalar misresolved: %+v", set.Rules)
	}
}

func TestYAMLRejections(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"root sequence", "- example.org\n"},
		{"root scalar", "example.org\n"},
		{"missing payload key", "rules:\n  - example.org\n"},
		{"payload plus extra key", "payload:\n  - example.org\nextra: 1\n"},
		{"payload not sequence", "payload: example.org\n"},
		{"payload mapping item", "payload:\n  - key: value\n"},
		{"payload numeric item", "payload:\n  - 123\n"},
		{"payload bool item", "payload:\n  - true\n"},
		{"duplicate payload keys", "payload:\n  - example.org\npayload:\n  - example.net\n"},
		{"two documents", "payload:\n  - example.org\n---\npayload:\n  - example.net\n"},
		{"html error page", "<!DOCTYPE html><html><body>404</body></html>\n"},
		{"alias", "payload: &a\n  - example.org\nagain: *a\n"},
		{"merge key", "payload:\n  - example.org\n<<: {x: 1}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := parseYAML(t, rule.Domain, tt.content); err == nil {
				t.Fatalf("%s accepted", tt.name)
			}
		})
	}
}

func TestYAMLAliasRejected(t *testing.T) {
	content := "base: &anchor\n  - example.org\npayload: *anchor\n"
	if _, _, err := parseYAML(t, rule.Domain, content); err == nil {
		t.Fatal("alias into payload accepted")
	}
}

func TestYAMLEmptyPayload(t *testing.T) {
	set, stats, err := parseYAML(t, rule.Domain, "payload: []\n")
	if err != nil {
		t.Fatalf("empty payload rejected: %v", err)
	}
	if len(set.Rules) != 0 || stats.Valid != 0 {
		t.Fatalf("empty payload produced %+v", set.Rules)
	}
}

func TestYAMLByteBudget(t *testing.T) {
	item := "- '" + strings.Repeat("a", 1<<10) + "'\n"
	content := "payload:\n" + strings.Repeat(item, MaxSourceBytes>>10+2)
	if _, _, err := parseYAML(t, rule.Domain, content); err == nil {
		t.Fatal("yaml byte budget not enforced")
	}
}

func FuzzParseText(f *testing.F) {
	f.Add("example.org\n+.example.net\n")
	f.Add("DOMAIN,api.example.org\nIP-CIDR,192.0.2.0/24,no-resolve\n")
	f.Add("# comment\n; alt\n")
	f.Add("\xef\xbb\xbfexample.org\r\n")
	f.Add("a,b,c,d\n")
	f.Add(string([]byte{0x00}))
	f.Fuzz(func(_ *testing.T, s string) {
		p := NewText()
		ctx := context.Background()
		_, _, _ = p.Parse(ctx, rule.Domain, strings.NewReader(s))
		_, _, _ = p.Parse(ctx, rule.IPCIDR, strings.NewReader(s))
		_, _, _ = p.Parse(ctx, rule.Classical, strings.NewReader(s))
	})
}

func FuzzParseYAML(f *testing.F) {
	f.Add("payload:\n  - 'example.org'\n")
	f.Add("payload:\n  - 123\n")
	f.Add("payload: []\n")
	f.Add("---\npayload: []\n---\n")
	f.Add("payload: &a [*b]\n")
	f.Fuzz(func(_ *testing.T, s string) {
		p := NewYAML()
		_, _, _ = p.Parse(context.Background(), rule.Domain, strings.NewReader(s))
	})
}

func FuzzParseClassical(f *testing.F) {
	f.Add("DOMAIN,example.org")
	f.Add("IP-CIDR,192.0.2.0/24,no-resolve")
	f.Add("AND,((DOMAIN,x),(DST-PORT,443))")
	f.Add("DOMAIN-SUFFIX,x,DIRECT")
	f.Add(",,")
	f.Fuzz(func(_ *testing.T, s string) {
		if _, err := parseClassicalLine(s); err != nil {
			return
		}
	})
}
