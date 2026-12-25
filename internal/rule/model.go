// Package rule 定义 parser、processor 和 compiler 共用的规则中间表示（IR）。IR 只承载匹配语义——绝不承载代理策略动作。
package rule

// Behavior 是 Mihomo rule-provider 的 behavior。它决定规则在匹配时的含义；输出格式由 compiler 单独选择。
type Behavior string

// 受支持的 provider behavior。
const (
	Domain    Behavior = "domain"
	IPCIDR    Behavior = "ipcidr"
	Classical Behavior = "classical"
)

// Kind 是单条规则的语义类型。SUBDOMAIN_ONLY 只存在于 IR 内部，绝不会作为 classical 关键字输出。
type Kind string

// 规则种类。与 classical 兼容的集合是 DOMAIN、DOMAIN-SUFFIX、DOMAIN-KEYWORD、IP-CIDR、IP-CIDR6 和 PROCESS-NAME。
const (
	ExactDomain   Kind = "DOMAIN"
	SuffixDomain  Kind = "DOMAIN-SUFFIX"
	SubdomainOnly Kind = "DOMAIN-SUBDOMAIN-ONLY"
	DomainKeyword Kind = "DOMAIN-KEYWORD"
	CIDR4         Kind = "IP-CIDR"
	CIDR6         Kind = "IP-CIDR6"
	ProcessName   Kind = "PROCESS-NAME"
)

// Rule 是单条已 normalize 的规则。Value 已是规范形式：域名为小写 ASCII，CIDR 使用 netip.Prefix.String() 形式。
type Rule struct {
	Kind      Kind
	Value     string
	NoResolve bool
}

// Key 是规则的语义身份：Key 相同的两条规则匹配完全相同的流量。dedup 作用于 Key。
type Key struct {
	Kind      Kind
	Value     string
	NoResolve bool
}

// Key 返回规则的语义身份。
func (r Rule) Key() Key {
	return Key(r)
}

// Set 是单一 behavior 的已处理规则集合，带有稳定 ID。
type Set struct {
	ID       string
	Behavior Behavior
	Rules    []Rule
}
