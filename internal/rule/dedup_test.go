package rule

import (
	"errors"
	"testing"

	"github.com/samber/oops"
)

func TestNormalizeDomain(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"Example.ORG", "example.org", false},
		{"example.org.", "example.org", false},
		{" Example.ORG ", "example.org", false},
		{"xn--fiq228c.com", "xn--fiq228c.com", false},
		{"中文.com", "xn--fiq228c.com", false},
		{"localhost", "localhost", false},
		{"a-b.example.org", "a-b.example.org", false},
		// 应被拒绝的用例
		{"", "", true},
		{"https://example.org", "", true},
		{"foo..bar", "", true},
		{"192.0.2.1", "", true},
		{"1.2.3.04", "", true},
		{"*.example.org", "", true},
		{"exa mple.org", "", true},
		{"exa,mple.org", "", true},
		{"-bad.example.org", "", true},
		{"bad-.example.org", "", true},
		{string(make([]byte, 300)), "", true},
		{"exa\tmple.org", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := NormalizeDomain(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("NormalizeDomain(%q) = %q, want error", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeDomain(%q) error: %v", tt.in, err)
			}
			if got != tt.want {
				t.Fatalf("NormalizeDomain(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseDomainPattern(t *testing.T) {
	tests := []struct {
		in      string
		want    Kind
		value   string
		wantErr bool
	}{
		{"example.org", ExactDomain, "example.org", false},
		{"+.example.org", SuffixDomain, "example.org", false},
		{".example.org", SubdomainOnly, "example.org", false},
		{"*.example.org", "", "", true},
		{"a.*.example.org", "", "", true},
		{"+.example.org.", SuffixDomain, "example.org", false},
		{"", "", "", true},
		{"+.foo..bar", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			kind, value, err := ParseDomainPattern(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseDomainPattern(%q) = %q %q, want error", tt.in, kind, value)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDomainPattern(%q) error: %v", tt.in, err)
			}
			if kind != tt.want || value != tt.value {
				t.Fatalf("ParseDomainPattern(%q) = %q %q, want %q %q", tt.in, kind, value, tt.want, tt.value)
			}
		})
	}
}

func TestNormalizePrefix(t *testing.T) {
	tests := []struct {
		in      string
		kind    Kind
		want    string
		wantErr bool
	}{
		{"192.0.2.0/24", CIDR4, "192.0.2.0/24", false},
		{"192.0.2.1/24", CIDR4, "192.0.2.0/24", false}, // host bits 已掩码
		{"2001:db8::1/32", CIDR6, "2001:db8::/32", false},
		{"192.0.2.0", CIDR4, "", true}, // 缺少 bits
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			p, err := NormalizePrefix(tt.in, tt.kind)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("NormalizePrefix(%q) = %q, want error", tt.in, p)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizePrefix(%q) error: %v", tt.in, err)
			}
			if got := SerializePrefix(p); got != tt.want {
				t.Fatalf("NormalizePrefix(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}

	// 无论值是否有效，地址族不匹配都会被拒绝。
	if _, err := NormalizePrefix("192.0.2.0/24", CIDR6); err == nil {
		t.Fatal("IPv4 prefix accepted as CIDR6, want family mismatch error")
	}
	if _, err := NormalizePrefix("2001:db8::/32", CIDR4); err == nil {
		t.Fatal("IPv6 prefix accepted as CIDR4, want family mismatch error")
	}
	if _, err := NormalizePrefix("::ffff:192.0.2.0/120", CIDR4); err == nil {
		t.Fatal("IPv4-mapped IPv6 accepted, want mapped/zone error")
	}
	if _, err := NormalizePrefix("fe80::1%eth0/64", CIDR6); err == nil {
		t.Fatal("zoned IPv6 accepted, want mapped/zone error")
	}
}

func TestNormalizeBarePrefix(t *testing.T) {
	p, kind, err := NormalizeBarePrefix("2001:db8::1/32")
	if err != nil {
		t.Fatalf("NormalizeBarePrefix error: %v", err)
	}
	if kind != CIDR6 || SerializePrefix(p) != "2001:db8::/32" {
		t.Fatalf("got %s %s, want CIDR6 2001:db8::/32", kind, p)
	}

	p, kind, err = NormalizeBarePrefix("192.0.2.128/25")
	if err != nil {
		t.Fatalf("NormalizeBarePrefix error: %v", err)
	}
	if kind != CIDR4 || SerializePrefix(p) != "192.0.2.128/25" {
		t.Fatalf("got %s %s, want CIDR4 192.0.2.128/25", kind, p)
	}

	if _, _, err := NormalizeBarePrefix("not-a-prefix"); err == nil {
		t.Fatal("garbage accepted, want error")
	}
	_, _, err = NormalizeBarePrefix("bad")
	var oopsErr oops.OopsError
	ok := errors.As(err, &oopsErr)
	if err == nil || !ok || oopsErr.Domain() != "rule" {
		t.Fatalf("error should be oops.OopsError in domain rule, got %T %v", err, err)
	}
}

func TestDedupPreservesKindAndOption(t *testing.T) {
	in := []Rule{
		{Kind: ExactDomain, Value: "example.org"},
		{Kind: SuffixDomain, Value: "example.org"},
		{Kind: ExactDomain, Value: "example.org"},
		{Kind: CIDR4, Value: "192.0.2.0/24"},
		{Kind: CIDR4, Value: "192.0.2.0/24", NoResolve: true},
	}
	got := Dedup(in)
	if len(got) != 4 {
		t.Fatalf("got %d rules, want 4", len(got))
	}
	if got[0].Kind != ExactDomain || got[1].Kind != SuffixDomain {
		t.Fatal("first occurrence order or rule kind was changed")
	}
	if !got[3].NoResolve {
		t.Fatal("no-resolve option was lost")
	}
	if len(in) != 5 {
		t.Fatal("input slice was modified")
	}
}

func TestDedupEmpty(t *testing.T) {
	got := Dedup(nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("Dedup(nil) = %v, want empty non-nil slice", got)
	}
}

func TestSortRules(t *testing.T) {
	domain := []Rule{
		{Kind: SuffixDomain, Value: "b.example.org"},
		{Kind: ExactDomain, Value: "a.example.org"},
		{Kind: SubdomainOnly, Value: "c.example.org"},
	}
	SortRules(domain, Domain)
	want := []Kind{ExactDomain, SuffixDomain, SubdomainOnly}
	for i, k := range want {
		if domain[i].Kind != k {
			t.Fatalf("rule %d kind = %s, want %s", i, domain[i].Kind, k)
		}
	}

	cidr := []Rule{
		{Kind: CIDR6, Value: "2001:db8::/32"},
		{Kind: CIDR4, Value: "192.0.2.0/25"},
		{Kind: CIDR4, Value: "10.0.0.0/8"},
		{Kind: CIDR4, Value: "192.0.2.0/24"},
		{Kind: CIDR4, Value: "2.0.0.0/8"},
	}
	SortRules(cidr, IPCIDR)
	wantCIDR := []string{"2.0.0.0/8", "10.0.0.0/8", "192.0.2.0/24", "192.0.2.0/25", "2001:db8::/32"}
	for i, want := range wantCIDR {
		if cidr[i].Value != want {
			t.Fatalf("cidr[%d] = %s %s, want %s", i, cidr[i].Kind, cidr[i].Value, want)
		}
	}

	// classical 保持原有顺序
	classical := []Rule{
		{Kind: SuffixDomain, Value: "z.example.org"},
		{Kind: ExactDomain, Value: "a.example.org"},
	}
	SortRules(classical, Classical)
	if classical[0].Value != "z.example.org" {
		t.Fatal("classical rules were reordered")
	}
}
