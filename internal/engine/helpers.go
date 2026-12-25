package engine

import (
	"bytes"
	"context"

	"github.com/rockcookies/clash-rule-cn/internal/config"
	"github.com/rockcookies/clash-rule-cn/internal/processor"
	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

// behaviorOf 把 config behavior 转换为 IR behavior。
func behaviorOf(b config.Behavior) rule.Behavior {
	return rule.Behavior(b)
}

func newByteReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }

// mergeInputs 委托给 processor 包。
func mergeInputs(id string, b rule.Behavior, inputs []rule.Set) rule.Set {
	return processor.MergeInputs(id, b, inputs)
}

// sortForOutput 委托给 processor 包。
func sortForOutput(set *rule.Set) { processor.SortForOutput(set) }

// runProcessors 按声明顺序应用 processor 链。
func (e *Engine) runProcessors(set rule.Set, chain []config.Processor) (rule.Set, error) {
	for _, step := range chain {
		p, err := e.procs.Get(step.Type)
		if err != nil {
			return rule.Set{}, err
		}
		set, err = p.Process(context.Background(), set)
		if err != nil {
			return rule.Set{}, err
		}
	}
	return set, nil
}
