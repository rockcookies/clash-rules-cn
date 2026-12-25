// Package parser 将原始 provider 输入（Clash YAML payload 或按行的文本）转换为已校验的规则 IR。format 与 behavior 始终显式声明——parser 绝不猜测（PRD F03）。
package parser

import (
	"context"
	"io"

	"github.com/samber/oops"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

var ob = oops.In("parser")

// oopsJoin 将多个 error 合并为一条 oops error 链。
func oopsJoin(errs ...error) error {
	return oops.Join(errs...)
}

// Format 标识一种输入序列化格式。注册于 CLI 的 parser registry；未知 format 在配置预检时被拒绝。
type Format string

// 本 engine 认识的输入 format（M0）。
const (
	FormatYAML Format = "yaml"
	FormatText Format = "text"
)

// Parser 将一份原始输入转换为显式声明 behavior 的规则 IR。实现必须无状态，且可安全并发使用。
type Parser interface {
	Format() Format
	Parse(ctx context.Context, behavior rule.Behavior, r io.Reader) (rule.Set, rule.Stats, error)
}

// Limits 限定单个 source 可包含的内容规模（PRD §12 budget）。
const (
	MaxSourceEntries  = 1_000_000
	MaxRecordedErrors = 20
)
