package engine

import (
	"bytes"
	"text/template"

	"github.com/rockcookies/clash-rule-cn/internal/rule"
)

// readmeTmpl 渲染发布的 README；构造上确定。
var readmeTmpl = template.Must(template.New("readme").Parse(`# clash-rule-cn rule snapshot

Generated provider files for Clash/Mihomo ` + "`rule-providers`" + `. Machine-readable
identity lives in ` + "`manifest.json`" + `; integrity via ` + "`SHA256SUMS`" + `.

## Collections

{{range .Rulesets}}- {{.ID}} ({{.Behavior}}): rules/{{.ID}}.yaml, rules/{{.ID}}.list
{{end}}
## Consumption

` + "```yaml" + `
rule-providers:
  cn-direct:
    type: http
    behavior: domain
    format: yaml
    url: https://raw.githubusercontent.com/OWNER/clash-rule-cn/rules/rules/cn-direct.yaml
    path: ./providers/cn-direct.yaml
    interval: 86400
rules:
  - RULE-SET,cn-direct,DIRECT
` + "```" + `

Set OWNER to the publishing repository. Choose behavior/format per
collection; MRS outputs are not part of this snapshot yet. A failed sync
never empties these files: the branch keeps the last verified snapshot.
`))

type readmeRuleset struct {
	ID       string
	Behavior string
}

// generateReadme 为候选快照渲染 README.md。
func (e *Engine) generateReadme(finalSets []rule.Set) []byte {
	items := make([]readmeRuleset, 0, len(finalSets))
	for _, set := range finalSets {
		items = append(items, readmeRuleset{ID: set.ID, Behavior: string(set.Behavior)})
	}
	var buf bytes.Buffer
	_ = readmeTmpl.Execute(&buf, map[string]any{"Rulesets": items})
	return buf.Bytes()
}
