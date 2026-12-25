package rule

import (
	"cmp"
	"slices"
)

// Dedup 保留每个语义 Key 的首次出现，并保持输入顺序。不修改输入 slice。
func Dedup(in []Rule) []Rule {
	seen := make(map[Key]struct{}, len(in))
	out := make([]Rule, 0, len(in))
	for _, r := range in {
		k := r.Key()
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, r)
	}
	return out
}

// SortRules 为编译以确定性方式排序规则：domain 集合按 (Kind, Value) 排序；ipcidr 按地址族、地址、bits 依次排序。classical 集合必须保持输入顺序，原样返回。
func SortRules(rules []Rule, b Behavior) {
	switch b {
	case Domain, IPCIDR:
		slices.SortFunc(rules, func(a, b Rule) int {
			if c := cmp.Compare(kindOrder(a.Kind), kindOrder(b.Kind)); c != 0 {
				return c
			}
			return cmp.Compare(a.Value, b.Value)
		})
	default:
		// classical：顺序即语义，绝不重排。
	}
}

func kindOrder(k Kind) int {
	switch k {
	case ExactDomain, CIDR4:
		return 0
	case SuffixDomain, CIDR6:
		return 1
	case SubdomainOnly:
		return 2
	default:
		return 3
	}
}
