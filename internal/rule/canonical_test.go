package rule

import (
	"slices"
	"testing"
)

func TestCanonicalizeDomains(t *testing.T) {
	tests := []struct {
		name string
		in   []Rule
		want []Rule
	}{
		{
			name: "exact and subdomain-only merge into suffix",
			in: []Rule{
				{Kind: ExactDomain, Value: "example.com"},
				{Kind: SubdomainOnly, Value: "example.com"},
			},
			want: []Rule{{Kind: SuffixDomain, Value: "example.com"}},
		},
		{
			name: "subdomain-only plus exact absorbs descendants",
			in: []Rule{
				{Kind: SubdomainOnly, Value: "example.com"},
				{Kind: ExactDomain, Value: "example.com"},
				{Kind: ExactDomain, Value: "api.example.com"},
			},
			want: []Rule{{Kind: SuffixDomain, Value: "example.com"}},
		},
		{
			name: "suffix absorbs exact subdomain-only and deeper suffixes",
			in: []Rule{
				{Kind: SuffixDomain, Value: "example.com"},
				{Kind: ExactDomain, Value: "example.com"},
				{Kind: SubdomainOnly, Value: "example.com"},
				{Kind: ExactDomain, Value: "api.example.com"},
				{Kind: SuffixDomain, Value: "sub.example.com"},
				{Kind: SubdomainOnly, Value: "deep.sub.example.com"},
			},
			want: []Rule{{Kind: SuffixDomain, Value: "example.com"}},
		},
		{
			name: "exact plus subdomain-only absorbs proper descendants",
			in: []Rule{
				{Kind: SubdomainOnly, Value: "example.com"},
				{Kind: ExactDomain, Value: "example.com"},
				{Kind: ExactDomain, Value: "api.example.com"},
				{Kind: SuffixDomain, Value: "sub.example.com"},
				{Kind: SubdomainOnly, Value: "b.example.com"},
			},
			want: []Rule{{Kind: SuffixDomain, Value: "example.com"}},
		},
		{
			name: "parent suffix absorbs child suffix",
			in: []Rule{
				{Kind: SuffixDomain, Value: "a.com"},
				{Kind: SuffixDomain, Value: "sub.a.com"},
			},
			want: []Rule{{Kind: SuffixDomain, Value: "a.com"}},
		},
		{
			name: "subdomain-only absorbs deep exact",
			in: []Rule{
				{Kind: SubdomainOnly, Value: "a.com"},
				{Kind: ExactDomain, Value: "x.y.a.com"},
			},
			want: []Rule{{Kind: SubdomainOnly, Value: "a.com"}},
		},
		{
			name: "label boundary prevents partial suffix match",
			in: []Rule{
				{Kind: SuffixDomain, Value: "ample.com"},
				{Kind: ExactDomain, Value: "example.com"},
			},
			want: []Rule{
				{Kind: SuffixDomain, Value: "ample.com"},
				{Kind: ExactDomain, Value: "example.com"},
			},
		},
		{
			name: "single label tld suffix absorbs children",
			in: []Rule{
				{Kind: SuffixDomain, Value: "cn"},
				{Kind: ExactDomain, Value: "foo.cn"},
				{Kind: SuffixDomain, Value: "bar.cn"},
			},
			want: []Rule{{Kind: SuffixDomain, Value: "cn"}},
		},
		{
			name: "siblings remain",
			in: []Rule{
				{Kind: SuffixDomain, Value: "example.com"},
				{Kind: SuffixDomain, Value: "other.com"},
				{Kind: ExactDomain, Value: "example.net"},
			},
			want: []Rule{
				{Kind: SuffixDomain, Value: "example.com"},
				{Kind: SuffixDomain, Value: "other.com"},
				{Kind: ExactDomain, Value: "example.net"},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Canonicalize(tc.in, Domain)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Canonicalize = %+v, want %+v", got, tc.want)
			}
			if again := Canonicalize(got, Domain); !slices.Equal(again, got) {
				t.Fatalf("Canonicalize not idempotent: %+v -> %+v", got, again)
			}
		})
	}
}

func TestCanonicalizeDomainInputImmutable(t *testing.T) {
	in := []Rule{
		{Kind: SuffixDomain, Value: "example.com"},
		{Kind: ExactDomain, Value: "api.example.com"},
	}
	orig := slices.Clone(in)
	_ = Canonicalize(in, Domain)
	if !slices.Equal(in, orig) {
		t.Fatalf("Canonicalize mutated input: %+v", in)
	}
}

func TestCanonicalizeClassicalPreservesOrderAndContent(t *testing.T) {
	in := []Rule{
		{Kind: DomainKeyword, Value: "ExampleCorp"},
		{Kind: SuffixDomain, Value: "example.com"},
		{Kind: ExactDomain, Value: "api.example.com"},
		{Kind: CIDR4, Value: "192.0.2.0/24", NoResolve: true},
		{Kind: ProcessName, Value: "example.exe"},
	}
	got := Canonicalize(in, Classical)
	if !slices.Equal(got, in) {
		t.Fatalf("classical changed: %+v", got)
	}
}

func TestCanonicalizeIPCIDR(t *testing.T) {
	tests := []struct {
		name string
		in   []Rule
		want []Rule
	}{
		{
			name: "supernet absorbs nested prefixes",
			in: []Rule{
				{Kind: CIDR4, Value: "10.1.0.0/16"},
				{Kind: CIDR4, Value: "10.2.3.0/24"},
				{Kind: CIDR4, Value: "10.0.0.0/8"},
			},
			want: []Rule{{Kind: CIDR4, Value: "10.0.0.0/8"}},
		},
		{
			name: "aligned siblings chain merge",
			in: []Rule{
				{Kind: CIDR4, Value: "10.0.2.0/24"},
				{Kind: CIDR4, Value: "10.0.0.0/24"},
				{Kind: CIDR4, Value: "10.0.3.0/24"},
				{Kind: CIDR4, Value: "10.0.1.0/24"},
			},
			want: []Rule{{Kind: CIDR4, Value: "10.0.0.0/22"}},
		},
		{
			name: "different length adjacent prefixes stay separate",
			in: []Rule{
				{Kind: CIDR4, Value: "10.0.0.0/25"},
				{Kind: CIDR4, Value: "10.0.0.128/26"},
			},
			want: []Rule{
				{Kind: CIDR4, Value: "10.0.0.0/25"},
				{Kind: CIDR4, Value: "10.0.0.128/26"},
			},
		},
		{
			name: "touching non-siblings stay separate",
			in: []Rule{
				{Kind: CIDR4, Value: "10.0.0.0/25"},
				{Kind: CIDR4, Value: "10.0.1.0/25"},
			},
			want: []Rule{
				{Kind: CIDR4, Value: "10.0.0.0/25"},
				{Kind: CIDR4, Value: "10.0.1.0/25"},
			},
		},
		{
			name: "ipv4 zero prefix absorbs all ipv4",
			in: []Rule{
				{Kind: CIDR4, Value: "10.0.0.0/8"},
				{Kind: CIDR4, Value: "0.0.0.0/0"},
			},
			want: []Rule{{Kind: CIDR4, Value: "0.0.0.0/0"}},
		},
		{
			name: "mixed families keep v4 before v6",
			in: []Rule{
				{Kind: CIDR6, Value: "2001:db8::/32"},
				{Kind: CIDR4, Value: "192.0.2.0/24"},
			},
			want: []Rule{
				{Kind: CIDR4, Value: "192.0.2.0/24"},
				{Kind: CIDR6, Value: "2001:db8::/32"},
			},
		},
		{
			name: "ipv6 aligned siblings merge",
			in: []Rule{
				{Kind: CIDR6, Value: "2001:db8::/33"},
				{Kind: CIDR6, Value: "2001:db8:8000::/33"},
			},
			want: []Rule{{Kind: CIDR6, Value: "2001:db8::/32"}},
		},
		{
			name: "duplicates collapse",
			in: []Rule{
				{Kind: CIDR4, Value: "192.0.2.0/24"},
				{Kind: CIDR4, Value: "192.0.2.0/24"},
			},
			want: []Rule{{Kind: CIDR4, Value: "192.0.2.0/24"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Canonicalize(tc.in, IPCIDR)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Canonicalize = %+v, want %+v", got, tc.want)
			}
			if again := Canonicalize(got, IPCIDR); !slices.Equal(again, got) {
				t.Fatalf("Canonicalize not idempotent: %+v -> %+v", got, again)
			}
		})
	}
}
