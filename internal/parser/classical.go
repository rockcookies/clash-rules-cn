package parser

import (
	"strings"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

// parseItem 按声明的 behavior 校验单条 provider 条目，并返回对应的 IR 规则。它是所有输入行和所有 YAML payload 条目的唯一语义闸口。
func parseItem(behavior rule.Behavior, raw string) (rule.Rule, error) {
	switch behavior {
	case rule.Domain:
		kind, value, err := rule.ParseDomainPattern(raw)
		if err != nil {
			return rule.Rule{}, err
		}
		return rule.Rule{Kind: kind, Value: value}, nil
	case rule.IPCIDR:
		p, kind, err := rule.NormalizeBarePrefix(raw)
		if err != nil {
			return rule.Rule{}, err
		}
		return rule.Rule{Kind: kind, Value: rule.SerializePrefix(p)}, nil
	case rule.Classical:
		return parseClassicalLine(raw)
	default:
		return rule.Rule{}, ob.Errorf("unsupported behavior")
	}
}

// parseClassicalLine 解析 `KIND,value[,no-resolve]`。未知 kind 与多余 option 一律 fail-closed；策略动作（DIRECT/PROXY）不是 provider 条目，按不支持的 kind 拒绝（PRD §7.1）。
func parseClassicalLine(line string) (rule.Rule, error) {
	parts := strings.Split(line, ",")
	if len(parts) < 2 {
		return rule.Rule{}, ob.Errorf("classical rule needs kind and value")
	}
	kind := rule.Kind(strings.ToUpper(strings.TrimSpace(parts[0])))
	value := strings.TrimSpace(parts[1])
	if len(parts) > 3 {
		return rule.Rule{}, ob.With("options", len(parts)-2).Errorf("too many classical options")
	}
	noResolve := false
	if len(parts) == 3 {
		if parts[2] != "no-resolve" {
			return rule.Rule{}, ob.Errorf("unsupported classical option")
		}
		noResolve = true
	}
	if value == "" {
		return rule.Rule{}, ob.Errorf("empty classical value")
	}

	switch kind {
	case rule.ExactDomain, rule.SuffixDomain:
		v, err := rule.NormalizeDomain(value)
		if err != nil {
			return rule.Rule{}, err
		}
		return rule.Rule{Kind: kind, Value: v}, nil
	case rule.DomainKeyword, rule.ProcessName:
		// 原样保留：normalize 会改变匹配语义（PRD §7.1）。
		return rule.Rule{Kind: kind, Value: value}, nil
	case rule.CIDR4, rule.CIDR6:
		p, err := rule.NormalizePrefix(value, kind)
		if err != nil {
			return rule.Rule{}, err
		}
		return rule.Rule{Kind: kind, Value: rule.SerializePrefix(p), NoResolve: noResolve}, nil
	default:
		return rule.Rule{}, ob.With("kind", string(kind)).Errorf("unsupported classical kind")
	}
}
