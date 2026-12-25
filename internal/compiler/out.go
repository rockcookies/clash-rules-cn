package compiler

import (
	"bufio"
	"context"
	"io"

	"github.com/samber/oops"
	"go.yaml.in/yaml/v3"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

var ob = oops.In("compiler")

// yamlOut 写出单个 `payload:` 映射，标量统一使用单引号，因此
// `+.example.net` 这类值不需要手工构造转义（PRD §8.1）。
type yamlOut struct{}

// NewYAML 返回 yaml 格式的编译器。
func NewYAML() Compiler { return yamlOut{} }

func (yamlOut) Format() Format { return FormatYAML }

func (yamlOut) Supports(b rule.Behavior) bool { return b.Valid() }

func (yamlOut) Compile(_ context.Context, set rule.Set, w io.Writer) error {
	lines, err := serializeAll(set)
	if err != nil {
		return err
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, s := range lines {
		seq.Content = append(seq.Content, &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Style: yaml.SingleQuotedStyle,
			Value: s,
		})
	}
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "payload"}, seq,
	}}
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return ob.Wrapf(err, "encode yaml artifact")
	}
	return ob.Wrapf(enc.Close(), "close yaml encoder")
}

// textOut 每行写一条规则，LF 行尾，末尾带一个换行符。
type textOut struct{}

// NewText 返回 text 格式的编译器。
func NewText() Compiler { return textOut{} }

func (textOut) Format() Format { return FormatText }

func (textOut) Supports(b rule.Behavior) bool { return b.Valid() }

func (textOut) Compile(_ context.Context, set rule.Set, w io.Writer) error {
	lines, err := serializeAll(set)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(w)
	for _, line := range lines {
		if _, err := bw.WriteString(line); err != nil {
			return ob.Wrapf(err, "write text artifact")
		}
		if err := bw.WriteByte('\n'); err != nil {
			return ob.Wrapf(err, "write text artifact")
		}
	}
	return ob.Wrapf(bw.Flush(), "flush text artifact")
}

// serializeAll 渲染每条规则，遇到任何不匹配都直接失败（fail-closed）。
func serializeAll(set rule.Set) ([]string, error) {
	lines := make([]string, 0, len(set.Rules))
	for _, r := range set.Rules {
		line, err := SerializeRule(set.Behavior, r)
		if err != nil {
			return nil, ob.With("ruleset_id", set.ID).Wrapf(err, "serialize rule set")
		}
		lines = append(lines, line)
	}
	return lines, nil
}
