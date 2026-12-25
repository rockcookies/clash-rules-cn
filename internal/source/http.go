package source

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

const (
	maxAttempts    = 4 // 1 次初始 + 3 次重试
	maxSourceBytes = 64 << 20
	requestTimeout = 30 * time.Second
)

// backoffBase 是首次重试的基础等待；测试可覆盖以加速。
var backoffBase = 500 * time.Millisecond

// HTTPFetcher 用标准 http.Client 拉取远程源，带指数退避重试。
type HTTPFetcher struct {
	client *http.Client
	sleep  func(ctx context.Context, d time.Duration) error
}

// NewHTTP 返回使用默认 Transport（支持环境代理与重定向）的 fetcher。
func NewHTTP() *HTTPFetcher {
	return &HTTPFetcher{
		client: &http.Client{Timeout: requestTimeout},
		sleep:  sleepCtx,
	}
}

// Fetch 拉取 rawURL 的完整响应体；网络错误与 408/429/5xx 按指数退避重试。
func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := range maxAttempts {
		if err := ctx.Err(); err != nil {
			return nil, ob.Wrapf(err, "fetch canceled")
		}
		body, err := f.fetchOnce(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		var statusErr *HTTPStatusError
		switch {
		case errors.As(err, &statusErr):
			if !statusErr.Retryable {
				return nil, ob.With("url", rawURL).With("status", statusErr.Code).Wrapf(err, "fetch rejected")
			}
			lastErr = err
		case isRetryableNetErr(err):
			lastErr = err
		default:
			return nil, ob.With("url", rawURL).Wrapf(err, "fetch failed")
		}
		if attempt == maxAttempts-1 {
			break
		}
		wait := backoffDelay(attempt)
		if d, ok := retryAfterDelay(retryAfterOf(err)); ok {
			wait = d
		}
		if wait > 0 {
			if err := f.sleep(ctx, wait); err != nil {
				return nil, ob.Wrapf(err, "fetch canceled")
			}
		}
	}
	return nil, ob.With("url", rawURL).Wrapf(lastErr, "fetch retries exhausted")
}

func (f *HTTPFetcher) fetchOnce(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, ob.Wrapf(err, "build request")
	}
	req.Header.Set("User-Agent", "clash-rule-cn")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	if resp.ContentLength > maxSourceBytes {
		return nil, ob.With("limit", maxSourceBytes).Errorf("source exceeds size limit")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return nil, ob.Wrapf(err, "read source body")
	}
	if len(body) > maxSourceBytes {
		return nil, ob.With("limit", maxSourceBytes).Errorf("source exceeds size limit")
	}
	return body, nil
}

func retryAfterOf(err error) string {
	if statusErr, ok := errors.AsType[*HTTPStatusError](err); ok {
		return statusErr.RetryAfter
	}
	return ""
}

// retryAfterDelay 解析 Retry-After 值（秒数或 HTTP 日期），上限 30 秒。
// ok=false 表示 header 缺失或无法解析；ok=true 且 d==0 表示立即重试。
func retryAfterDelay(v string) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return min(time.Duration(secs)*time.Second, 30*time.Second), true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := max(time.Until(t), 0)
		return min(d, 30*time.Second), true
	}
	return 0, false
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

// backoffDelay 返回第 n 次重试（从 0 计）带半抖动的指数退避等待：
// 基础间隔倍增，封顶 4 次，范围 [d/2, d]。
func backoffDelay(n int) time.Duration {
	n = max(0, min(n, 4))
	d := backoffBase << n
	if d <= 0 {
		return 0
	}
	half := d / 2
	return half + rand.N(half+1)
}
