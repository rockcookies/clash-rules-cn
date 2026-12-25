package rule

import (
	"net/netip"
	"strings"

	"github.com/samber/oops"
	"golang.org/x/net/idna"
)

var ob = oops.In("rule")

// isDomainLabelChar 报告 c 是否为小写 LDH 字符。
func isDomainLabelChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
}

// NormalizeDomain 将裸域名规范化：经 IDNA lookup 转为小写 ASCII，移除末尾的一个根点，并做逐标签健全性检查。仅适用于 EXACT/SUFFIX/SUBDOMAIN-ONLY 值——DOMAIN-KEYWORD 和 PROCESS-NAME 原样保留（PRD §7.1）。
func NormalizeDomain(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, ".")
	if s == "" || strings.ContainsAny(s, "/:*@?#\\\x00, \t\r\n") {
		return "", ob.With("length", len(s)).Errorf("invalid domain syntax")
	}
	ascii, err := idna.Lookup.ToASCII(s)
	if err != nil {
		return "", ob.Wrapf(err, "invalid IDNA")
	}
	ascii = strings.ToLower(ascii)
	if len(ascii) > 253 {
		return "", ob.With("length", len(ascii)).Errorf("domain too long")
	}
	if _, err := netip.ParseAddr(ascii); err == nil {
		return "", ob.Errorf("IP is not a domain")
	}
	labels := strings.Split(ascii, ".")
	// 纯数字的末标签永远不会是有效的公网域名，但某些解析器仍会把它当作地址读取（如 "1.2.3.04"）；保守起见予以拒绝。
	if isAllDigits(labels[len(labels)-1]) {
		return "", ob.Errorf("numeric TLD rejected")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", ob.With("label_length", len(label)).Errorf("invalid domain label")
		}
		for i := range len(label) {
			if !isDomainLabelChar(label[i]) {
				return "", ob.Errorf("invalid domain character")
			}
		}
	}
	return ascii, nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ParseDomainPattern 解析带 pattern 前缀的域名规则值：`+.x` → SuffixDomain，`.x` → SubdomainOnly，无前缀 → ExactDomain。M0 不支持 wildcard，直接拒绝而不是静默放宽为 suffix（PRD §7.1）。
func ParseDomainPattern(s string) (Kind, string, error) {
	s = strings.TrimSpace(s)
	if strings.ContainsRune(s, '*') {
		return "", "", ob.Errorf("wildcard domain unsupported")
	}
	switch {
	case strings.HasPrefix(s, "+."):
		v, err := NormalizeDomain(s[2:])
		return SuffixDomain, v, err
	case strings.HasPrefix(s, "."):
		v, err := NormalizeDomain(s[1:])
		return SubdomainOnly, v, err
	default:
		v, err := NormalizeDomain(s)
		return ExactDomain, v, err
	}
}

// NormalizePrefix 为显式声明的 kind 解析 classical CIDR 值：掩掉 host bits，并拒绝 mapped IPv6、zone 以及地址族不匹配（PRD §7.2）。
func NormalizePrefix(value string, expected Kind) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(value))
	if err != nil {
		return netip.Prefix{}, ob.Wrapf(err, "invalid prefix")
	}
	if p.Addr().Is4In6() || p.Addr().Zone() != "" {
		return netip.Prefix{}, ob.Errorf("mapped IPv6 or zone unsupported")
	}
	if expected == CIDR4 && !p.Addr().Is4() || expected == CIDR6 && !p.Addr().Is6() {
		return netip.Prefix{}, ob.Errorf("address family mismatch")
	}
	return p.Masked(), nil
}

// NormalizeBarePrefix 解析 ipcidr provider 的 CIDR：kind 由地址族推导得出，而不是逐条规则声明。
func NormalizeBarePrefix(value string) (netip.Prefix, Kind, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(value))
	if err != nil {
		return netip.Prefix{}, "", ob.Wrapf(err, "invalid prefix")
	}
	if p.Addr().Is4In6() || p.Addr().Zone() != "" {
		return netip.Prefix{}, "", ob.Errorf("mapped IPv6 or zone unsupported")
	}
	kind := Kind(CIDR6)
	if p.Addr().Is4() {
		kind = CIDR4
	}
	return p.Masked(), kind, nil
}

// SerializePrefix 以规范字符串形式输出已掩码的 prefix。
func SerializePrefix(p netip.Prefix) string {
	return p.Masked().String()
}
