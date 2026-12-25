package parser

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/samber/oops"
	"go.yaml.in/yaml/v3"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

// MaxSourceBytes 为整篇文档的 decode 兜底；fetch 层对每个 source 施加同样的 budget（PRD §12）。
const MaxSourceBytes = 32 << 20

// yamlParser 读取严格的 `payload:` 序列。凡超出「单个 mapping 且仅含一个 string-sequence 键」的内容一律 fail-closed：多余文档、alias 或 anchor 节点、merge key、嵌套值和非字符串 scalar 全部拒绝（PRD §7.1）。
type yamlParser struct{}

// NewYAML 返回 YAML 格式的 parser。
func NewYAML() Parser { return yamlParser{} }

func (yamlParser) Format() Format { return FormatYAML }

func (yamlParser) Parse(ctx context.Context, behavior rule.Behavior, r io.Reader) (rule.Set, rule.Stats, error) {
	stats := rule.Stats{ByKind: map[rule.Kind]int{}}
	set := rule.Set{Behavior: behavior}

	data, err := io.ReadAll(io.LimitReader(r, MaxSourceBytes+1))
	if err != nil {
		return set, stats, ob.Wrapf(err, "read yaml source")
	}
	if len(data) > MaxSourceBytes {
		return set, stats, ob.With("max_bytes", MaxSourceBytes).Errorf("yaml source exceeds byte budget")
	}
	data = []byte(strings.TrimPrefix(string(data), "\uFEFF"))

	dec := yaml.NewDecoder(bytes.NewReader(data))
	root := yaml.Node{}
	if err := dec.Decode(&root); err != nil {
		return set, stats, ob.Wrapf(err, "decode yaml")
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return set, stats, ob.Errorf("only one yaml document is supported")
	}
	// decode 进 Node 会得到 document 包装；真正的 root 在其内部。
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = *root.Content[0]
	}
	items, err := payloadItems(&root)
	if err != nil {
		return set, stats, err
	}
	collector := newErrorCollector()
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return set, stats, ob.Wrapf(err, "parse canceled")
		}
		ruleOut, err := parseItem(behavior, item.Value)
		if err != nil {
			collector.add(item.Line, err)
			continue
		}
		ruleOut.Origin.Line = item.Line
		set.Rules = append(set.Rules, ruleOut)
		stats.Valid++
		stats.ByKind[ruleOut.Kind]++
	}
	if err := collector.finish(&stats); err != nil {
		return set, stats, err
	}
	stats.TotalLines = len(items)
	stats.UniqueValid = len(rule.Dedup(set.Rules))
	return set, stats, nil
}

type payloadItem struct {
	Value string
	Line  int
}

// payloadItems 校验文档结构并返回 payload 中的 scalar。
func payloadItems(root *yaml.Node) ([]payloadItem, error) {
	if root.Kind == 0 {
		return nil, ob.Errorf("empty yaml document")
	}
	if hasNodeAlias(root) || hasNodeAnchor(root) {
		return nil, ob.Errorf("yaml aliases and anchors are not supported")
	}
	if root.Kind != yaml.MappingNode || root.Tag != "!!map" {
		return nil, oops.In("parser").With("kind", root.Kind).Errorf("yaml root must be a mapping")
	}
	if len(root.Content) != 2 {
		return nil, ob.With("keys", len(root.Content)/2).Errorf("payload must be the only key")
	}
	key, seq := root.Content[0], root.Content[1]
	if key.Tag == "!!merge" {
		return nil, ob.Errorf("yaml merge keys are not supported")
	}
	if key.Kind != yaml.ScalarNode || key.Value != "payload" {
		return nil, ob.Errorf("payload must be the only key")
	}
	if seq.Kind != yaml.SequenceNode || seq.Tag != "!!seq" {
		return nil, ob.Errorf("payload must be a sequence")
	}
	if len(seq.Content) > MaxSourceEntries {
		return nil, ob.With("entries", len(seq.Content)).Errorf("source entry budget exceeded")
	}
	items := make([]payloadItem, 0, len(seq.Content))
	for _, node := range seq.Content {
		if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
			return nil, ob.With("line", node.Line).Errorf("payload items must be string scalars")
		}
		items = append(items, payloadItem{Value: node.Value, Line: node.Line})
	}
	return items, nil
}

// hasNodeAlias 报告子树中是否有节点解析了 alias。
func hasNodeAlias(n *yaml.Node) bool {
	if n == nil {
		return false
	}
	if n.Alias != nil {
		return true
	}
	return slices.ContainsFunc(n.Content, hasNodeAlias)
}

// hasNodeAnchor 报告子树中是否有节点声明了 anchor。
func hasNodeAnchor(n *yaml.Node) bool {
	if n == nil {
		return false
	}
	if n.Anchor != "" {
		return true
	}
	return slices.ContainsFunc(n.Content, hasNodeAnchor)
}
