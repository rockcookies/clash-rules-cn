// Package processor 承载已声明的 IR 变换。Processor 只接受已校验的 IR——
// 绝不接触网络或文件系统（PRD §5.2）。
package processor

import (
	"context"
	"sync"

	"github.com/samber/oops"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

var ob = oops.In("processor")

// Processor 变换一个规则集。
type Processor interface {
	ID() string
	Process(ctx context.Context, set rule.Set) (rule.Set, error)
}

// normalize 是一个声明的 pipeline 阶段；canonicalization 本身在 parse 时
// 完成，因此该阶段是恒等 pass，用来让配置契约保持显式。
type normalizeProc struct{}

func (normalizeProc) ID() string { return "normalize" }

func (normalizeProc) Process(_ context.Context, set rule.Set) (rule.Set, error) {
	return set, nil
}

// dedup 移除完全相同的语义重复项，保留首次出现。
type dedupProc struct{}

func (dedupProc) ID() string { return "dedup" }

func (dedupProc) Process(_ context.Context, set rule.Set) (rule.Set, error) {
	set.Rules = rule.Dedup(set.Rules)
	return set, nil
}

// Registry 将 processor ID 解析到对应实现。
type Registry struct {
	mu   sync.RWMutex
	byID map[string]Processor
}

// NewRegistry 返回一个空注册表。
func NewRegistry() *Registry {
	return &Registry{byID: map[string]Processor{}}
}

// Register 添加一个 processor；重复 ID 在启动时立即报错
// （PRD §5.2 注册表契约）。
func (r *Registry) Register(p Processor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[p.ID()]; ok {
		panic(ob.With("processor", p.ID()).Errorf("duplicate processor registration"))
	}
	r.byID[p.ID()] = p
}

// Get 解析单个 processor。
func (r *Registry) Get(id string) (Processor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byID[id]
	if !ok {
		return nil, ob.With("processor", id).Errorf("processor not registered")
	}
	return p, nil
}

// Builtins 返回 M0 的 processor 实现。
func Builtins() []Processor {
	return []Processor{normalizeProc{}, dedupProc{}}
}

// MergeInputs 按声明顺序拼接各输入的规则；结果是一个携带 ruleset 身份的
// 全新集合。
func MergeInputs(id string, b rule.Behavior, inputs []rule.Set) rule.Set {
	total := 0
	for _, in := range inputs {
		total += len(in.Rules)
	}
	rules := make([]rule.Rule, 0, total)
	for _, in := range inputs {
		rules = append(rules, in.Rules...)
	}
	return rule.Set{ID: id, Behavior: b, Rules: rules}
}

// SortForOutput 应用确定性排序契约（PRD §7.4）：domain/ipcidr 集合按规范
// 顺序排序，classical 保持原有顺序。
func SortForOutput(set *rule.Set) {
	rule.SortRules(set.Rules, set.Behavior)
}
