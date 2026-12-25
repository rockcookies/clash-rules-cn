// Package parser 把上游原始字节解析为规则字符串，并按 behavior 转换为规则 IR。
// 解析器通过包内注册表按显式名字选用，新增格式只需写一个函数并在注册表加一行。
package parser

import (
	"net/netip"
	"strings"

	"github.com/samber/oops"

	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

var ob = oops.In("parser")

// Parser 把上游原始字节解析为规则字符串列表。
type Parser func(data []byte) ([]string, error)

var parsers = map[string]Parser{
	"yaml": parsePayloadYAML,
	"text": parseTextLines,
	"cidr": parseCIDRLines,
}

// Get 返回指定名字的解析器；名字必须显式指定（空名字或未知名字返回 false）。
func Get(name string) (Parser, bool) {
	p, ok := parsers[name]
	return p, ok
}

// Convert 按 behavior 把原始条目转换为规范 IR；无法解析的条目跳过并计入 skipped。
func Convert(behavior rule.Behavior, items []string) (rules []rule.Rule, skipped int) {
	rules = make([]rule.Rule, 0, len(items))
	for _, item := range items {
		r, err := parseItem(behavior, item)
		if err != nil {
			skipped++
			continue
		}
		rules = append(rules, r)
	}
	return rules, skipped
}

func parseTextLines(data []byte) ([]string, error) {
	text := strings.ReplaceAll(string(stripBOM(data)), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	items := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		items = append(items, line)
	}
	return items, nil
}

func parseCIDRLines(data []byte) ([]string, error) {
	lines, err := parseTextLines(data)
	if err != nil {
		return nil, err
	}
	items := make([]string, 0, len(lines))
	for _, line := range lines {
		if _, parseErr := netip.ParsePrefix(line); parseErr == nil {
			items = append(items, line)
		}
	}
	return items, nil
}
