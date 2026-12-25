// Package compiler 将规则 IR 渲染为 provider 输出字节。输出是确定性的：
// 相同的 IR 与编译器版本总是产出字节一致的 artifact（PRD F05，§8.1）。
package compiler

import (
	"context"
	"io"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

// Format 标识一种输出序列化格式。
type Format string

// 本引擎产出的输出格式（M0）。
const (
	FormatYAML Format = "yaml"
	FormatText Format = "text"
)

// Compiler 将一个规则集渲染到输出流。实现是无状态的，可安全并发使用。
type Compiler interface {
	Format() Format
	Supports(behavior rule.Behavior) bool
	Compile(ctx context.Context, set rule.Set, w io.Writer) error
}

// SerializeRule 按 set 的 behavior 渲染一条规则。映射关系由 PRD §8.1 固定：
// domain 重新拼上模式前缀，classical 重新拼上 kind 关键字与选项，ipcidr
// 只输出裸的规范 CIDR。behavior 无法表达的 kind 直接报错，而不是跳过。
func SerializeRule(b rule.Behavior, r rule.Rule) (string, error) {
	switch b {
	case rule.Domain:
		switch r.Kind {
		case rule.ExactDomain:
			return r.Value, nil
		case rule.SuffixDomain:
			return "+." + r.Value, nil
		case rule.SubdomainOnly:
			return "." + r.Value, nil
		default:
			return "", ob.With("kind", string(r.Kind)).Errorf("kind not expressible in domain behavior")
		}
	case rule.IPCIDR:
		switch r.Kind {
		case rule.CIDR4, rule.CIDR6:
			return r.Value, nil
		default:
			return "", ob.With("kind", string(r.Kind)).Errorf("kind not expressible in ipcidr behavior")
		}
	case rule.Classical:
		line := string(r.Kind) + "," + r.Value
		if r.NoResolve {
			line += ",no-resolve"
		}
		return line, nil
	default:
		return "", ob.Errorf("unsupported behavior")
	}
}
