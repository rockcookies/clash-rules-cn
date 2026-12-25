package parser

import (
	"errors"
	"strings"
	"testing"

	"github.com/samber/oops"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

func parseText(t *testing.T, behavior rule.Behavior, content string) (rule.Set, rule.Stats, error) {
	t.Helper()
	p := NewText()
	return p.Parse(t.Context(), behavior, strings.NewReader(content))
}

func parseYAML(t *testing.T, behavior rule.Behavior, content string) (rule.Set, rule.Stats, error) {
	t.Helper()
	p := NewYAML()
	return p.Parse(t.Context(), behavior, strings.NewReader(content))
}

func TestTextDomainParse(t *testing.T) {
	content := "# comment\n" +
		"; alt comment\n" +
		"\n" +
		"Example.ORG\n" +
		"+.example.net\n" +
		".only-subdomains.example\n"
	set, stats, err := parseText(t, rule.Domain, content)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if len(set.Rules) != 3 {
		t.Fatalf("got %d rules, want 3", len(set.Rules))
	}
	if set.Rules[0].Kind != rule.ExactDomain || set.Rules[0].Value != "example.org" {
		t.Fatalf("rule 0 = %s %s", set.Rules[0].Kind, set.Rules[0].Value)
	}
	if set.Rules[1].Kind != rule.SuffixDomain {
		t.Fatalf("rule 1 kind = %s", set.Rules[1].Kind)
	}
	if set.Rules[2].Kind != rule.SubdomainOnly {
		t.Fatalf("rule 2 kind = %s", set.Rules[2].Kind)
	}
	if set.Rules[0].Origin.Line != 4 {
		t.Fatalf("origin line = %d, want 4", set.Rules[0].Origin.Line)
	}
	if stats.TotalLines != 6 || stats.Comments != 2 || stats.Valid != 3 || stats.UniqueValid != 3 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestTextBOMAndCRLF(t *testing.T) {
	set, _, err := parseText(t, rule.Domain, "\ufeffexample.org\r\n+.example.net\r\n")
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if len(set.Rules) != 2 || set.Rules[0].Value != "example.org" {
		t.Fatalf("BOM/CRLF handling broke parsing: %+v", set.Rules)
	}
}

func TestTextInvalidEncoding(t *testing.T) {
	if _, stats, err := parseText(t, rule.Domain, "example.org\nfoo\x00bar\n"); err == nil {
		t.Fatal("NUL byte accepted")
	} else if stats.Invalid != 1 {
		t.Fatalf("invalid count = %d, want 1", stats.Invalid)
	}

	// 行号必须出现在 error 链中。
	_, _, err := parseText(t, rule.Domain, "ok.example\nhttps://bad.example\n")
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error should locate line 2, got %v", err)
	}
}

func TestTextMaxErrorsCapped(t *testing.T) {
	content := strings.Repeat("https://bad.example\n", 30)
	_, stats, err := parseText(t, rule.Domain, content)
	if err == nil {
		t.Fatal("all-invalid input accepted")
	}
	if stats.Invalid != 30 {
		t.Fatalf("invalid total = %d, want 30", stats.Invalid)
	}
	// oops context 携带未截断的总数；消息链最多容纳 MaxRecordedErrors 条带定位的错误。
	var oopsErr oops.OopsError
	ok := errors.As(err, &oopsErr)
	if !ok {
		t.Fatalf("error should be oops.OopsError, got %T", err)
	}
	if total, ok := oopsErr.Context()["invalid_total"].(int); !ok || total != 30 {
		t.Fatalf("context invalid_total = %v, want 30", oopsErr.Context()["invalid_total"])
	}
}

func TestTextLineTooLong(t *testing.T) {
	content := strings.Repeat("a", 128<<10)
	if _, _, err := parseText(t, rule.Domain, content); err == nil {
		t.Fatal("overlong line accepted")
	}
}

func TestTextEntryBudget(t *testing.T) {
	content := strings.Repeat("example.org\n", MaxSourceEntries+1)
	if _, _, err := parseText(t, rule.Domain, content); err == nil {
		t.Fatal("entry budget not enforced")
	}
}

func TestTextIPCIDR(t *testing.T) {
	content := "192.0.2.0/25\n192.0.2.128/25\n2001:db8::1/32\n# merged host bits below\n192.0.2.5/25\n"
	set, stats, err := parseText(t, rule.IPCIDR, content)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if len(set.Rules) != 4 || stats.UniqueValid != 3 {
		t.Fatalf("rules=%d unique=%d, want 4/3", len(set.Rules), stats.UniqueValid)
	}
	if set.Rules[2].Value != "2001:db8::/32" {
		t.Fatalf("v6 value = %s", set.Rules[2].Value)
	}
	if set.Rules[2].Kind != rule.CIDR6 {
		t.Fatalf("v6 kind = %s", set.Rules[2].Kind)
	}
}

func TestTextClassical(t *testing.T) {
	content := strings.Join([]string{
		"DOMAIN,api.example.org",
		"DOMAIN-SUFFIX,example.net",
		"DOMAIN-KEYWORD,ExampleCorp",
		"IP-CIDR,192.0.2.0/24,no-resolve",
		"IP-CIDR6,2001:db8::/32,no-resolve",
		"PROCESS-NAME,example.exe",
	}, "\n") + "\n"
	set, stats, err := parseText(t, rule.Classical, content)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if len(set.Rules) != 6 || stats.UniqueValid != 6 {
		t.Fatalf("rules=%d unique=%d, want 6/6", len(set.Rules), stats.UniqueValid)
	}
	if set.Rules[2].Value != "ExampleCorp" {
		t.Fatalf("keyword case changed: %s", set.Rules[2].Value)
	}
	if !set.Rules[3].NoResolve {
		t.Fatal("no-resolve option was lost")
	}
}

func TestTextClassicalRejections(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{"strategy action", "DOMAIN-SUFFIX,example.org,DIRECT"},
		{"unsupported kind", "DST-PORT,443"},
		{"and logic", "AND,((DOMAIN,example.org),(DST-PORT,443))"},
		{"family mismatch", "IP-CIDR6,192.0.2.0/24"},
		{"extra option", "IP-CIDR,192.0.2.0/24,no-resolve,extra"},
		{"missing value", "DOMAIN"},
		{"empty value", "DOMAIN,"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := parseText(t, rule.Classical, tt.line+"\n"); err == nil {
				t.Fatalf("%q accepted", tt.line)
			}
		})
	}
}

func TestBehaviorMismatch(t *testing.T) {
	// domain behavior 下使用 classical 语法：逗号被 domain 语法拒绝。
	if _, _, err := parseText(t, rule.Domain, "DOMAIN-SUFFIX,example.org\n"); err == nil {
		t.Fatal("classical line accepted under domain behavior")
	}
	// classical behavior 下使用裸域名：缺少 kind。
	if _, _, err := parseText(t, rule.Classical, "example.org\n"); err == nil {
		t.Fatal("bare domain accepted under classical behavior")
	}
	// ipcidr behavior 下的 classical DOMAIN-KEYWORD。
	if _, _, err := parseText(t, rule.IPCIDR, "192.0.2.0/24\nstuff\n"); err == nil {
		t.Fatal("junk accepted under ipcidr behavior")
	}
}
