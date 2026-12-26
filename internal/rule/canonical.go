package rule

import (
	"cmp"
	"net/netip"
	"slices"
)

// Canonicalize 无损规范化规则集合：domain 合并同名精确与子域规则并剔除被后缀包含的条目；
// ipcidr 吸收被超网包含的前缀并合并同长对齐兄弟前缀；其余 behavior 原样返回副本。
// 不修改输入 slice。
func Canonicalize(rules []Rule, b Behavior) []Rule {
	switch b {
	case Domain:
		return pruneDomains(rules)
	case IPCIDR:
		return mergePrefixes(rules)
	default:
		return slices.Clone(rules)
	}
}

func pruneDomains(rules []Rule) []Rule {
	subOnly := make(map[string]struct{}, len(rules))
	for _, r := range rules {
		if r.Kind == SubdomainOnly {
			subOnly[r.Value] = struct{}{}
		}
	}
	promoted := make([]Rule, 0, len(rules))
	for _, r := range rules {
		if r.Kind == ExactDomain {
			if _, ok := subOnly[r.Value]; ok {
				r.Kind = SuffixDomain
			}
		}
		promoted = append(promoted, r)
	}
	rules = Dedup(promoted)

	suffixes := make(map[string]struct{}, len(rules))
	for _, r := range rules {
		if r.Kind == SuffixDomain {
			suffixes[r.Value] = struct{}{}
		}
	}

	out := make([]Rule, 0, len(rules))
	for _, r := range rules {
		if keepDomainRule(r, suffixes, subOnly) {
			out = append(out, r)
		}
	}
	return out
}

func keepDomainRule(r Rule, suffixes, subOnly map[string]struct{}) bool {
	if _, ok := suffixes[r.Value]; ok {
		if r.Kind != SuffixDomain {
			return false
		}
		return !hasProperAncestor(r.Value, suffixes)
	}
	return !hasProperAncestor(r.Value, suffixes) && !hasProperAncestor(r.Value, subOnly)
}

func hasProperAncestor(d string, set map[string]struct{}) bool {
	for i := range len(d) {
		if d[i] == '.' {
			if _, ok := set[d[i+1:]]; ok {
				return true
			}
		}
	}
	return false
}

func mergePrefixes(rules []Rule) []Rule {
	prefixes := make([]netip.Prefix, 0, len(rules))
	var passthrough []Rule
	for _, r := range rules {
		p, err := netip.ParsePrefix(r.Value)
		if err != nil {
			passthrough = append(passthrough, r)
			continue
		}
		prefixes = append(prefixes, p.Masked())
	}
	slices.SortFunc(prefixes, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return cmp.Compare(a.Bits(), b.Bits())
	})
	stack := make([]netip.Prefix, 0, len(prefixes))
	for _, p := range prefixes {
		absorbed := false
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			if top.Contains(p.Addr()) {
				absorbed = true
				break
			}
			if top.Bits() != p.Bits() || top.Bits() == 0 {
				break
			}
			parent := netip.PrefixFrom(top.Addr(), top.Bits()-1).Masked()
			if !parent.Contains(p.Addr()) {
				break
			}
			stack = stack[:len(stack)-1]
			p = parent
		}
		if !absorbed {
			stack = append(stack, p)
		}
	}
	out := make([]Rule, 0, len(stack)+len(passthrough))
	for _, p := range stack {
		kind := CIDR6
		if p.Addr().Is4() {
			kind = CIDR4
		}
		out = append(out, Rule{Kind: kind, Value: SerializePrefix(p)})
	}
	return append(out, passthrough...)
}
