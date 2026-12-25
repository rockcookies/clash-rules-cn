package parser

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

// textParser 读取按行组织的 provider 文件。只识别整行注释（# / ;）；行内注释与 CSV quoting 在 M0 中不受支持，由条目 parser 拒绝（PRD §7.1）。
type textParser struct{}

// NewText 返回 text 格式的 parser。
func NewText() Parser { return textParser{} }

func (textParser) Format() Format { return FormatText }

const (
	scannerInitialBuf = 16 << 10
	scannerMaxLine    = 64 << 10
)

func (textParser) Parse(ctx context.Context, behavior rule.Behavior, r io.Reader) (rule.Set, rule.Stats, error) {
	stats := rule.Stats{ByKind: map[rule.Kind]int{}}
	set := rule.Set{Behavior: behavior}
	collector := newErrorCollector()

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, scannerInitialBuf), scannerMaxLine)
	for n := 1; sc.Scan(); n++ {
		if err := ctx.Err(); err != nil {
			return set, stats, ob.Wrapf(err, "parse canceled")
		}
		line := sc.Text()
		stats.TotalLines++
		if n == 1 {
			line = strings.TrimPrefix(line, "\uFEFF") // UTF-8 BOM
		}
		if !utf8.ValidString(line) || strings.ContainsRune(line, '\x00') {
			collector.add(n, ob.Errorf("invalid encoding"))
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			stats.Comments++
			continue
		}
		if len(set.Rules) >= MaxSourceEntries {
			return set, stats, ob.With("limit", MaxSourceEntries).Errorf("source entry budget exceeded")
		}
		ruleOut, err := parseItem(behavior, trimmed)
		if err != nil {
			collector.add(n, err)
			continue
		}
		ruleOut.Origin.Line = n
		set.Rules = append(set.Rules, ruleOut)
		stats.Valid++
		stats.ByKind[ruleOut.Kind]++
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return set, stats, ob.With("max_line_bytes", scannerMaxLine).Errorf("line exceeds scanner budget")
		}
		return set, stats, ob.Wrapf(err, "read text source")
	}
	if err := collector.finish(&stats); err != nil {
		return set, stats, err
	}
	stats.UniqueValid = len(rule.Dedup(set.Rules))
	return set, stats, nil
}

// errorCollector 保存前 MaxRecordedErrors 条行级错误及总数，让失败仍可诊断，同时不回显不可信内容（PRD §7.3）。
type errorCollector struct {
	collected []error
	total     int
}

func newErrorCollector() *errorCollector {
	return &errorCollector{collected: make([]error, 0, MaxRecordedErrors)}
}

func (c *errorCollector) add(line int, err error) {
	c.total++
	if len(c.collected) < MaxRecordedErrors {
		// 行号是定位信息，应放进渲染出的消息里（PRD §7.3）；总数留在下方 oops context 中。
		c.collected = append(c.collected, ob.Wrapf(err, "line %d", line))
	}
}

func (c *errorCollector) finish(stats *rule.Stats) error {
	stats.Invalid = c.total
	if c.total == 0 {
		return nil
	}
	return ob.With("invalid_total", c.total).Wrapf(oopsJoin(c.collected...), "source has invalid rules")
}
