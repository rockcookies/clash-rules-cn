package rule

import (
	"testing"
)

// FuzzCanonicalDomain 向 CI 提供对抗性域名输入种子；corpus 在每个 PR 上运行，更深入的 fuzz 由人工执行（PRD §14.3）。
func FuzzCanonicalDomain(f *testing.F) {
	f.Add("example.org")
	f.Add("+.example.net")
	f.Add(".only-subdomains.example")
	f.Add("*.example.org")
	f.Add("https://example.org")
	f.Add("foo..bar")
	f.Add("192.0.2.1")
	f.Add("1.2.3.04")
	f.Add("中文.com")
	f.Add(string([]byte{0x00, 0x0a}))
	f.Add("+.")
	f.Add("../../../etc/passwd")
	f.Add("%2e%2e%2f")
	f.Add("a.b.c.d.e.f.g.h.i.j.k.l.m.n.o.p.q.r.s.t.u.v.w.x.y.z.example.org")
	f.Fuzz(func(_ *testing.T, s string) {
		// NormalizeDomain 绝不允许 panic；这里不限制输入能否被接受，因为任何输入被拒绝都是合法的。
		_, _, _ = ParseDomainPattern(s)
	})
}
