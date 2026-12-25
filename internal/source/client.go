package source

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"go4.org/netipx"
	"golang.org/x/sync/semaphore"
)

// HTTPStatusError 对非 2xx 响应分类。只有可重试的状态码才会进入 backoff 循环（PRD §6.1.4）。
type HTTPStatusError struct {
	Code       int
	RetryAfter string
	Retryable  bool
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("unexpected http status %d", e.Code)
}

// retryableStatus 按 PRD §6.1.4 判断状态码是否可重试。
func retryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// statusError 为状态码构建分类后的错误。
func statusError(code int, retryAfter string) *HTTPStatusError {
	return &HTTPStatusError{Code: code, RetryAfter: retryAfter, Retryable: retryableStatus(code)}
}

// deniedRanges 是拨号目标的显式 deny table（ADR-003）。仅凭 IsGlobalUnicast 检查并不足够。
func deniedRanges() *netipx.IPSet {
	var b netipx.IPSetBuilder
	for _, cidr := range []string{
		// IPv4
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
		"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
		"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
		"224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
		// IPv6
		"::/128", "::1/128", "::ffff:0:0/96", "64:ff9b::/96",
		"100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
	} {
		if p, err := netip.ParsePrefix(cidr); err == nil {
			b.AddPrefix(p)
		}
	}
	set, _ := b.IPSet()
	return set
}

// SafeClientOptions 配置加固的 HTTP client。
type SafeClientOptions struct {
	AllowHosts  []string
	Timeout     time.Duration
	DialTimeout time.Duration
}

// NewSafeClient 构建生产用 HTTP client：仅 HTTPS 的 allowlist、不继承代理、TLS 1.2+、拒绝重定向，
// 且 dialer 自行解析主机、只拨号公网地址（ADR-003）。ServerName 保持在原始主机名上，
// 因此固定 IP 不影响证书校验。
func NewSafeClient(opts SafeClientOptions) *http.Client {
	deny := deniedRanges()
	allowed := make(map[string]struct{}, len(opts.AllowHosts))
	for _, h := range opts.AllowHosts {
		allowed[strings.ToLower(h)] = struct{}{}
	}

	dialer := &net.Dialer{Timeout: opts.DialTimeout, Resolver: net.DefaultResolver}
	dialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, ob.Wrapf(err, "split dial address")
		}
		if port != "443" {
			return nil, ob.With("port", port).Errorf("dial port is not 443")
		}
		if _, ok := allowed[strings.ToLower(host)]; !ok {
			return nil, ob.With("host", host).Errorf("host not in allowlist")
		}
		ips, err := dialer.Resolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, ob.With("host", host).Errorf("resolve host failed")
		}
		var lastErr error
		for _, ipAddr := range ips {
			addr, ok := netip.AddrFromSlice(ipAddr.IP)
			if !ok {
				continue
			}
			addr = addr.Unmap()
			if addr.Zone() != "" || deny.Contains(addr) {
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = ob.With("host", host).Errorf("no dialable public address")
		}
		return nil, lastErr
	}

	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   4,
		MaxConnsPerHost:       8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   opts.Timeout,
		// 返回该错误即直接拒绝重定向；M0 的 allowlist 原始端点从不重定向（PRD §6.3）。
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// isRetryableNetErr 对传输层失败分类。拨号错误和超时视为瞬时错误；TLS 失败（x509/alert 错误的包装，不是 net.Error）保持为永久错误。
func isRetryableNetErr(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr)
}

// fetchLimiter 限制全局和每主机并发（PRD §6.1.2）。
type fetchLimiter struct {
	mu      sync.Mutex
	global  *semaphore.Weighted
	perHost map[string]*semaphore.Weighted
	limit   int64
}

func newFetchLimiter(globalLimit, perHostLimit int) *fetchLimiter {
	return &fetchLimiter{
		global:  semaphore.NewWeighted(int64(globalLimit)),
		perHost: make(map[string]*semaphore.Weighted),
		limit:   int64(perHostLimit),
	}
}

func (l *fetchLimiter) host(host string) *semaphore.Weighted {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, ok := l.perHost[host]
	if !ok {
		s = semaphore.NewWeighted(l.limit)
		l.perHost[host] = s
	}
	return s
}
