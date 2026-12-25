package compiler

import (
	"bufio"
	"context"
	"io"

	"go.yaml.in/yaml/v3"

	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

// CompileYAML 写出单个 `payload:` 映射，标量统一使用单引号，因此
// `+.example.net` 这类值不需要手工构造转义。
func CompileYAML(ctx context.Context, set rule.Set, w io.Writer) error {
	lines, err := serializeAll(ctx, set)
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

// CompileText 每行写一条规则，LF 行尾，末尾带一个换行符。
func CompileText(ctx context.Context, set rule.Set, w io.Writer) error {
	lines, err := serializeAll(ctx, set)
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
func serializeAll(ctx context.Context, set rule.Set) ([]string, error) {
	lines := make([]string, 0, len(set.Rules))
	for _, r := range set.Rules {
		if err := ctx.Err(); err != nil {
			return nil, ob.Wrapf(err, "compile canceled")
		}
		line, err := SerializeRule(set.Behavior, r)
		if err != nil {
			return nil, ob.With("ruleset_id", set.ID).Wrapf(err, "serialize rule set")
		}
		lines = append(lines, line)
	}
	return lines, nil
}
