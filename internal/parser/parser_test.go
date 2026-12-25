package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

func TestGetExplicitOnly(t *testing.T) {
	for _, name := range []string{"yaml", "text", "cidr"} {
		if _, ok := Get(name); !ok {
			t.Fatalf("parser %q missing", name)
		}
	}
	for _, name := range []string{"", "auto", "unknown"} {
		if _, ok := Get(name); ok {
			t.Fatalf("parser %q should not resolve", name)
		}
	}
}

func TestParsePayloadYAML(t *testing.T) {
	content := "payload:\n  - 'Example.ORG'\n  - '+.example.net'\n  - '.only-subdomains.example'\n"
	p, _ := Get("yaml")
	items, err := p([]byte(content))
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	rules, skipped := Convert(rule.Domain, items)
	if skipped != 0 || len(rules) != 3 {
		t.Fatalf("rules=%d skipped=%d", len(rules), skipped)
	}
	if rules[0].Kind != rule.ExactDomain || rules[0].Value != "example.org" {
		t.Fatalf("rule 0 = %s %s", rules[0].Kind, rules[0].Value)
	}
	if rules[1].Kind != rule.SuffixDomain || rules[1].Value != "example.net" {
		t.Fatalf("rule 1 = %s %s", rules[1].Kind, rules[1].Value)
	}
	if rules[2].Kind != rule.SubdomainOnly || rules[2].Value != "only-subdomains.example" {
		t.Fatalf("rule 2 = %s %s", rules[2].Kind, rules[2].Value)
	}
}

func TestParsePayloadYAMLQuotedPlusAndBOM(t *testing.T) {
	p, _ := Get("yaml")
	items, err := p([]byte("\ufeffpayload:\n  - +.example.net\n"))
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if len(items) != 1 || items[0] != "+.example.net" {
		t.Fatalf("items = %v", items)
	}
}

func TestParsePayloadYAMLEmptyAllowed(t *testing.T) {
	p, _ := Get("yaml")
	items, err := p([]byte("payload: []\n"))
	if err != nil {
		t.Fatalf("empty payload rejected: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %v", items)
	}
}

func TestParsePayloadYAMLMissingPayloadRejected(t *testing.T) {
	p, _ := Get("yaml")
	for _, content := range []string{
		"rules:\n  - example.org\n",
		"- example.org\n",
		"example.org\n",
		"payload: example.org\n",
		"payload:\n  - key: value\n",
	} {
		if _, err := p([]byte(content)); err == nil {
			t.Fatalf("%q accepted by yaml parser", content)
		}
	}
}

func TestParseTextLinesCommentsAndCRLF(t *testing.T) {
	p, _ := Get("text")
	items, err := p([]byte("# comment\r\na.example\r\n\r\n  +.example.org  \r\nb.example\r\n"))
	if err != nil {
		t.Fatalf("text parse error: %v", err)
	}
	want := []string{"a.example", "+.example.org", "b.example"}
	if !slices.Equal(items, want) {
		t.Fatalf("items = %v, want %v", items, want)
	}
}

func TestParseCIDRLines(t *testing.T) {
	p, _ := Get("cidr")
	items, err := p([]byte("# list\n192.0.2.0/24\njunk\n2001:db8::/32\n"))
	if err != nil {
		t.Fatalf("cidr parse error: %v", err)
	}
	if !slices.Equal(items, []string{"192.0.2.0/24", "2001:db8::/32"}) {
		t.Fatalf("items = %v", items)
	}
}

func TestConvertDomainSkipsInvalid(t *testing.T) {
	items := []string{"Example.ORG", "+.example.net", "https://bad.example", "DOMAIN-SUFFIX,x.example", "*", "123"}
	rules, skipped := Convert(rule.Domain, items)
	if len(rules) != 2 || skipped != 4 {
		t.Fatalf("rules=%d skipped=%d, want 2/4", len(rules), skipped)
	}
	if rules[0].Value != "example.org" || rules[1].Value != "example.net" {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestConvertIPCIDR(t *testing.T) {
	items := []string{"192.0.2.5/25", "2001:db8::1/32", "junk"}
	rules, skipped := Convert(rule.IPCIDR, items)
	if len(rules) != 2 || skipped != 1 {
		t.Fatalf("rules=%d skipped=%d, want 2/1", len(rules), skipped)
	}
	if rules[0].Kind != rule.CIDR4 || rules[0].Value != "192.0.2.0/25" {
		t.Fatalf("rule 0 = %s %s", rules[0].Kind, rules[0].Value)
	}
	if rules[1].Kind != rule.CIDR6 || rules[1].Value != "2001:db8::/32" {
		t.Fatalf("rule 1 = %s %s", rules[1].Kind, rules[1].Value)
	}
}

func TestConvertClassical(t *testing.T) {
	items := []string{
		"DOMAIN,api.example.org",
		"DOMAIN-SUFFIX,example.net",
		"DOMAIN-KEYWORD,ExampleCorp",
		"IP-CIDR,192.0.2.0/24,no-resolve",
		"PROCESS-NAME,example.exe",
		"DOMAIN-SUFFIX,example.org,DIRECT",
		"DST-PORT,443",
	}
	rules, skipped := Convert(rule.Classical, items)
	if len(rules) != 5 || skipped != 2 {
		t.Fatalf("rules=%d skipped=%d, want 5/2", len(rules), skipped)
	}
	if rules[2].Value != "ExampleCorp" {
		t.Fatalf("keyword case changed: %s", rules[2].Value)
	}
	if !rules[3].NoResolve {
		t.Fatal("no-resolve lost")
	}
}

func TestParseClassicalLineRejections(t *testing.T) {
	tests := []string{
		"DOMAIN-SUFFIX,example.org,DIRECT",
		"DST-PORT,443",
		"AND,((DOMAIN,example.org),(DST-PORT,443))",
		"IP-CIDR6,192.0.2.0/24",
		"IP-CIDR,192.0.2.0/24,no-resolve,extra",
		"DOMAIN",
		"DOMAIN,",
		"example.org",
	}
	for _, line := range tests {
		if _, err := parseClassicalLine(line); err == nil {
			t.Fatalf("%q accepted", line)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("payload:\n  - 'example.org'\n")
	f.Add("payload:\n  - '+.example.net'\n")
	f.Add("payload:\n  - 123\n")
	f.Add("payload: []\n")
	f.Add("payload:\n  - '192.0.2.0/24'\n")
	f.Add("payload:\n  - 'DOMAIN,example.org'\n")
	f.Add("# comment\n192.0.2.0/24\nexample.org\n")
	f.Fuzz(func(t *testing.T, s string) {
		for _, name := range []string{"yaml", "text", "cidr"} {
			p, ok := Get(name)
			if !ok {
				t.Fatalf("parser %q missing", name)
			}
			items, err := p([]byte(s))
			if err != nil {
				continue
			}
			for _, b := range []rule.Behavior{rule.Domain, rule.IPCIDR, rule.Classical} {
				rules, _ := Convert(b, items)
				if b != rule.Domain {
					continue
				}
				for _, r := range rules {
					norm, err := rule.NormalizeDomain(r.Value)
					if err != nil || norm != r.Value {
						t.Fatalf("domain rule not canonical: %+v -> %q (%v)", r, norm, err)
					}
				}
			}
		}
	})
}

func FuzzParseClassicalLine(f *testing.F) {
	f.Add("DOMAIN,example.org")
	f.Add("IP-CIDR,192.0.2.0/24,no-resolve")
	f.Add("AND,((DOMAIN,x),(DST-PORT,443))")
	f.Add("DOMAIN-SUFFIX,x,DIRECT")
	f.Add(",,")
	f.Fuzz(func(t *testing.T, s string) {
		r, err := parseClassicalLine(s)
		if err != nil {
			return
		}
		round := strings.Join([]string{string(r.Kind), r.Value}, ",")
		if r.NoResolve {
			round += ",no-resolve"
		}
		r2, err := parseClassicalLine(round)
		if err != nil || r2.Key() != r.Key() {
			t.Fatalf("classical round trip mismatch: %q -> %+v -> %q -> %+v %v", s, r, round, r2, err)
		}
	})
}
