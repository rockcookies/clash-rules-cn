package source

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rockcookies/clash-rule-cn/internal/cache"
)

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	addr, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatalf("parse %s: %v", s, err)
	}
	return addr
}

func testHTTPFetcher(t *testing.T, retries int, totalCap int64) *HTTPFetcher {
	t.Helper()
	var budget atomic.Int64
	return NewHTTP(HTTPOptions{
		Client:      &http.Client{Timeout: 5 * time.Second},
		CAS:         cache.NewStore(t.TempDir()),
		MetaDir:     t.TempDir(),
		Concurrency: 2,
		PerHost:     1,
		Retries:     retries,
		MaxBytes:    1 << 20,
		TotalBudget: &budget,
		TotalCap:    totalCap,
	})
}

func TestHTTPConditionalReuse(t *testing.T) {
	payload := []byte("payload:\n  - example.org\n")
	conditional := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conditional && r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		conditional = true
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	f := testHTTPFetcher(t, 0, 1<<20)
	ref := Ref{ID: "s", URL: srv.URL + "/direct.txt"}
	first, err := f.Fetch(ref)
	if err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	if first.Unchanged {
		t.Fatal("first fetch reported unchanged")
	}
	second, err := f.Fetch(ref)
	if err != nil {
		t.Fatalf("second fetch: %v", err)
	}
	if !second.Unchanged {
		t.Fatal("conditional fetch should report unchanged")
	}
	if string(second.Bytes) != string(payload) {
		t.Fatal("cached bytes differ")
	}
}

func TestHTTP304WithMissingBlobRecovers(t *testing.T) {
	payload := []byte("payload:\n  - example.org\n")
	var conditional bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conditional && r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		conditional = true
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	f := testHTTPFetcher(t, 0, 1<<20)
	ref := Ref{ID: "s", URL: srv.URL + "/x"}
	if _, err := f.Fetch(ref); err != nil {
		t.Fatalf("seed fetch: %v", err)
	}
	// 删除缓存 blob，使 304 复用必然失败并触发恢复。
	meta, _ := f.meta.load(ref.URL)
	blobPath := filepath.Join(f.cas.Root(), meta.BlobSHA256[:2], meta.BlobSHA256)
	if err := os.Remove(blobPath); err != nil {
		t.Fatalf("remove blob: %v", err)
	}
	res, err := f.Fetch(ref)
	if err != nil {
		t.Fatalf("recovery fetch: %v", err)
	}
	if res.Unchanged {
		t.Fatal("recovery should not claim unchanged")
	}
	if string(res.Bytes) != string(payload) {
		t.Fatalf("recovered bytes differ: got %q", res.Bytes)
	}
}

func TestHTTP429RetriesWithRetryAfter(t *testing.T) {
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		if attempts < 2 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	f := testHTTPFetcher(t, 2, 1<<20)
	res, err := f.Fetch(Ref{ID: "s", URL: srv.URL})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if string(res.Bytes) != "ok" || attempts != 2 {
		t.Fatalf("attempts=%d bytes=%q", attempts, res.Bytes)
	}
}

func TestHTTP404NotRetried(t *testing.T) {
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	f := testHTTPFetcher(t, 3, 1<<20)
	if _, err := f.Fetch(Ref{ID: "s", URL: srv.URL}); err == nil {
		t.Fatal("404 accepted")
	}
	if attempts != 1 {
		t.Fatalf("404 retried %d times", attempts)
	}
}

func TestHTTPOversizeRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 2<<20)) // 2 MiB，大于 1 MiB 上限
	}))
	defer srv.Close()
	f := testHTTPFetcher(t, 0, 1<<20)
	if _, err := f.Fetch(Ref{ID: "s", URL: srv.URL}); err == nil {
		t.Fatal("oversized source accepted")
	}
}

func TestHTTPTotalBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 4096))
	}))
	defer srv.Close()
	f := testHTTPFetcher(t, 0, 4097) // 预算恰好容纳一次 4 KiB 抓取
	ref := Ref{ID: "s", URL: srv.URL}
	if _, err := f.Fetch(ref); err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	if _, err := f.Fetch(ref); err == nil {
		t.Fatal("total budget not enforced")
	}
}

func TestHTTPRedirectRefused(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("final"))
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	f := testHTTPFetcher(t, 0, 1<<20)
	if _, err := f.Fetch(Ref{ID: "s", URL: srv.URL}); err == nil {
		t.Fatal("redirect followed")
	}
}

func TestSafeClientDenyList(t *testing.T) {
	deny := deniedRanges()
	for _, ip := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "224.0.0.1", "0.0.0.0", "255.255.255.255",
		"::1", "fe80::1", "fc00::1", "ff02::1", "2001:db8::1",
	} {
		if !deny.Contains(mustAddr(t, ip)) {
			t.Fatalf("%s not denied", ip)
		}
	}
	for _, ip := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		if deny.Contains(mustAddr(t, ip)) {
			t.Fatalf("%s wrongly denied", ip)
		}
	}
}

func TestSafeClientRefusesLoopback(t *testing.T) {
	// 端到端验证：即使主机在 allowlist 中，也绝不允许拨号 loopback（SSRF 防护，ADR-003）。
	// 生产约束保持生效。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("should never be reached"))
	}))
	defer srv.Close()
	client := NewSafeClient(SafeClientOptions{
		AllowHosts:  []string{hostOf(srv.URL)},
		Timeout:     3 * time.Second,
		DialTimeout: 2 * time.Second,
	})
	resp, err := client.Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("loopback dial succeeded")
	}
	if resp != nil {
		t.Fatal("response returned alongside error")
	}
}

func TestSafeClientRefusesUnknownHost(t *testing.T) {
	client := NewSafeClient(SafeClientOptions{AllowHosts: nil, Timeout: time.Second, DialTimeout: time.Second})
	if _, err := client.Get("https://" + net.JoinHostPort("example.invalid", "443")); err == nil {
		t.Fatal("non-allowlisted host accepted")
	}
}
