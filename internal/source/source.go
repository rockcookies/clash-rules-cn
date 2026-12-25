// Package source 用标准 HTTP 客户端拉取远程规则源，带指数退避重试。
package source

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/samber/oops"
)

var ob = oops.In("source")

// HTTPStatusError 对非 2xx 响应分类；只有可重试状态码进入退避循环。
type HTTPStatusError struct {
	Code       int
	RetryAfter string
	Retryable  bool
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("unexpected http status %d", e.Code)
}

func retryableStatus(code int) bool {
	return code == http.StatusRequestTimeout ||
		code == http.StatusTooManyRequests ||
		(code >= 500 && code <= 599)
}

func statusError(code int, retryAfter string) *HTTPStatusError {
	return &HTTPStatusError{Code: code, RetryAfter: retryAfter, Retryable: retryableStatus(code)}
}

// isRetryableNetErr 对传输层失败分类：超时与连接错误重试，TLS 证书错误不重试。
func isRetryableNetErr(err error) bool {
	if isTLSCertError(err) {
		return false
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

func isTLSCertError(err error) bool {
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return true
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return true
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return true
	}
	_, ok := errors.AsType[x509.CertificateInvalidError](err)
	return ok
}
