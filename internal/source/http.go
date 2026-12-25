package source

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rockcookies/clash-rule-cn/internal/cache"
)

// HTTPFetcher 在加固 client 之后拉取 HTTPS source，执行条件校验并缓存原始 blob（PRD §6.2）。
type HTTPFetcher struct {
	client   *http.Client
	cas      *cache.Store
	meta     *metaStore
	limiter  *fetchLimiter
	retries  int
	maxBytes int64
	// noValidators 跳过条件 validator 记录（--no-cache 模式，PRD §11.1）；原始 blob 仍然存储。
	noValidators bool
	// totalBudget 是整个运行共享的解压字节预算（PRD §6.1.5）；为 nil 时关闭记账，
	// 供自行管理边界的测试使用。
	totalBudget *atomic.Int64
	totalCap    int64
}

// HTTPOptions 装配一个共享的 fetcher 实例。
type HTTPOptions struct {
	Client      *http.Client
	CAS         *cache.Store
	MetaDir     string
	Concurrency int
	PerHost     int
	Retries     int
	MaxBytes    int64
	TotalBudget *atomic.Int64
	TotalCap    int64
}

// NewHTTP 返回共享的 HTTP fetcher。
func NewHTTP(opts HTTPOptions) *HTTPFetcher {
	client := opts.Client
	// 拒绝重定向是 fetch 契约的一部分（PRD §6.3）；即使测试注入普通 client 也强制执行。
	if client.CheckRedirect == nil {
		client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return &HTTPFetcher{
		client:      client,
		cas:         opts.CAS,
		meta:        newMetaStore(opts.MetaDir),
		limiter:     newFetchLimiter(opts.Concurrency, opts.PerHost),
		retries:     opts.Retries,
		maxBytes:    opts.MaxBytes,
		totalBudget: opts.TotalBudget,
		totalCap:    opts.TotalCap,
	}
}

// GetOnce 执行一次带硬性字节上限的条件 GET。调用方对收到的任何内容都重新计算哈希；
// 传输元数据从不可作为内容身份（PRD §6.2）。
func GetOnce(ctx context.Context, cli *http.Client, rawURL, etag, modified string, limit int64) (body []byte, header http.Header, unchanged bool, err error) {
	if limit <= 0 {
		return nil, nil, false, ob.Errorf("invalid source limit")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, false, ob.Wrapf(err, "build request")
	}
	req.Header.Set("User-Agent", "clash-rule-cn/1")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	} else if modified != "" {
		req.Header.Set("If-Modified-Since", modified)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, nil, false, err // 由调用方对传输层错误分类
	}
	defer func() { _ = resp.Body.Close() }()
	h := resp.Header.Clone()
	switch resp.StatusCode {
	case http.StatusNotModified:
		if etag == "" && modified == "" {
			return nil, h, false, ob.Errorf("unexpected 304")
		}
		return nil, h, true, nil
	case http.StatusOK:
		if resp.ContentLength > limit {
			return nil, h, false, ob.Errorf("source exceeds limit")
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil {
			return nil, h, false, ob.Wrapf(err, "read source body")
		}
		if int64(len(b)) > limit {
			return nil, h, false, ob.Errorf("source exceeds limit")
		}
		return b, h, false, nil
	default:
		return nil, h, false, statusError(resp.StatusCode, h.Get("Retry-After"))
	}
}

// Fetch 实现 Fetcher 接口，不带 deadline；engine 使用 FetchCtx。
func (f *HTTPFetcher) Fetch(ref Ref) (Resource, error) {
	return f.FetchCtx(context.Background(), ref)
}

// DisableValidators 为本次运行关闭条件请求记录（--no-cache / 离线诊断，PRD §11.1）。
func (f *HTTPFetcher) DisableValidators() { f.noValidators = true }

// FetchCtx 抓取一个 ref，带有限重试、条件复用和 CAS 存储。任何失败时，先前已发布的 snapshot 保持完好。
func (f *HTTPFetcher) FetchCtx(ctx context.Context, ref Ref) (Resource, error) {
	host := hostOf(ref.URL)
	if host == "" {
		return Resource{}, ob.With("source_id", ref.ID).Errorf("http ref has no host")
	}
	// 先占用主机限额，再占用全局限额，两者都只在尝试循环结束后释放（PRD §6.1.2）。
	hs := f.limiter.host(host)
	if err := hs.Acquire(ctx, 1); err != nil {
		return Resource{}, ob.Wrapf(err, "acquire host slot")
	}
	defer hs.Release(1)
	if err := f.limiter.global.Acquire(ctx, 1); err != nil {
		return Resource{}, ob.Wrapf(err, "acquire global slot")
	}
	defer f.limiter.global.Release(1)

	var meta sourceMeta
	if !f.noValidators {
		meta, _ = f.meta.load(ref.URL)
	}
	unconditionalRetry := false
	attempts := 0
	maxAttempts := f.retries + 1
	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			return Resource{}, ob.Wrapf(err, "fetch canceled")
		}
		etag, modified := meta.ETag, meta.LastModified
		if unconditionalRetry {
			etag, modified = "", ""
		}
		body, header, unchanged, err := GetOnce(ctx, f.client, ref.URL, etag, modified, f.maxBytes)
		if err == nil {
			if unchanged {
				res, ok := f.reuseCached(ref, meta)
				if ok {
					return res, nil
				}
				// 缓存 blob 丢失或损坏：不带 validator 重试一次，避免 304 无限循环
				// （PRD §6.1.3）；额外这一次尝试在重试预算之外追加。
				if !unconditionalRetry {
					unconditionalRetry = true
					maxAttempts++
					attempts++
					continue
				}
				return Resource{}, ob.With("source_id", ref.ID).Errorf("304 without reusable cached blob")
			}
			return f.storeBody(ref, body, header)
		}

		attempts++
		if statusErr, ok := errors.AsType[*HTTPStatusError](err); ok {
			if !statusErr.Retryable {
				return Resource{}, ob.With("source_id", ref.ID).With("status", statusErr.Code).Wrapf(err, "fetch rejected")
			}
			lastErr = err
		} else if isRetryableNetErr(err) {
			lastErr = err
		} else {
			return Resource{}, ob.With("source_id", ref.ID).Wrapf(err, "fetch failed")
		}
		if attempts >= maxAttempts {
			break
		}
		wait := max(retryAfterDelay(statusRetryAfter(err)), backoffDelay(attempts-1))
		if err := sleepCtx(ctx, wait); err != nil {
			return Resource{}, ob.Wrapf(err, "fetch canceled")
		}
	}
	if lastErr == nil {
		lastErr = ob.Errorf("fetch exhausted without a classifiable error")
	}
	return Resource{}, ob.With("source_id", ref.ID).Wrapf(lastErr, "fetch retries exhausted")
}

func statusRetryAfter(err error) string {
	if statusErr, ok := errors.AsType[*HTTPStatusError](err); ok {
		return statusErr.RetryAfter
	}
	return ""
}

func (f *HTTPFetcher) reuseCached(ref Ref, meta sourceMeta) (Resource, bool) {
	blob, err := f.cas.Read(meta.BlobSHA256)
	if err != nil {
		return Resource{}, false
	}
	return Resource{
		Ref:          ref,
		BlobSHA256:   meta.BlobSHA256,
		Bytes:        blob,
		ETag:         meta.ETag,
		LastModified: meta.LastModified,
		Unchanged:    true,
	}, true
}

func (f *HTTPFetcher) storeBody(ref Ref, body []byte, header http.Header) (Resource, error) {
	if f.totalBudget != nil {
		if f.totalBudget.Add(int64(len(body))) > f.totalCap {
			return Resource{}, ob.With("source_id", ref.ID).Errorf("total byte budget exceeded")
		}
	}
	digest, err := f.cas.Put(body)
	if err != nil {
		return Resource{}, ob.With("source_id", ref.ID).Wrapf(err, "store raw blob")
	}
	meta := sourceMeta{
		URL:          ref.URL,
		ETag:         header.Get("ETag"),
		LastModified: header.Get("Last-Modified"),
		BlobSHA256:   digest,
	}
	if f.noValidators {
		return Resource{Ref: ref, BlobSHA256: digest, Bytes: body}, nil
	}
	if err := f.meta.save(meta); err != nil {
		// blob 已存储；丢失 validator 只会让下一次运行损失一次条件命中。
		return Resource{Ref: ref, BlobSHA256: digest, Bytes: body}, nil
	}
	return Resource{Ref: ref, BlobSHA256: digest, Bytes: body, ETag: meta.ETag, LastModified: meta.LastModified}, nil
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// retryAfterDelay 解析 Retry-After 值（秒数或 HTTP 日期），上限 30 秒；0 表示无需等待。
func retryAfterDelay(v string) time.Duration {
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		return min(time.Duration(secs)*time.Second, 30*time.Second)
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return min(d, 30*time.Second)
		}
	}
	return 0
}

// sleepCtx 等待指定时长，取消时立即停止。
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// backoffDelay 返回第 n 次尝试（从 0 计）带 jitter 的指数退避等待，上限 8 秒。
func backoffDelay(n int) time.Duration {
	d := min(500*time.Millisecond<<n, 8*time.Second)
	return d/2 + rand.N(d/2+1)
}
