// Package source 将上游原始内容抓取进 CAS：allowlist 根内的本地文件，以及经过加固 client 的 HTTPS 端点
// （PRD §6）。上游字节始终只是数据，从不被执行。
package source

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/samber/oops"
)

var ob = oops.In("source")

// Kind 区分抓取机制。
type Kind string

// 支持的 source 类型（PRD §4.1）。
const (
	KindHTTP  Kind = "http"
	KindLocal Kind = "local"
)

// Ref 描述一个上游输入。所有字段都来自已校验的配置；fetcher 无论如何仍将 URL/Path 当作不可信数据。
type Ref struct {
	ID       string
	Kind     Kind
	URL      string
	Path     string
	Format   string
	Behavior string
}

// Resource 是一份抓取到的原始输入。Bytes 是解压后的 body；digest 只对这些字节计算，从不对传输元数据计算。
type Resource struct {
	Ref          Ref
	BlobSHA256   string
	Bytes        []byte
	ETag         string
	LastModified string
	Unchanged    bool // 304 路径：blob 已在 CAS 中且重新校验过
}

// Fetcher 抓取一个 ref。
type Fetcher interface {
	Fetch(ref Ref) (Resource, error)
}

// sourceMeta 是一个请求身份对应的持久化 validator 记录。
type sourceMeta struct {
	URL          string `json:"url"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	BlobSHA256   string `json:"blob_sha256"`
}

// metaStore 把 source validator 记录持久化到缓存根目录下。
type metaStore struct {
	root string
}

func newMetaStore(root string) *metaStore { return &metaStore{root: root} }

// identity 把规范化的请求 URL 哈希为文件系统安全的 key。
func identity(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:])
}

func (m *metaStore) path(id string) string {
	return filepath.Join(m.root, id+".json")
}

func (m *metaStore) load(url string) (sourceMeta, bool) {
	data, err := os.ReadFile(m.path(identity(url)))
	if err != nil {
		return sourceMeta{}, false
	}
	var meta sourceMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return sourceMeta{}, false // 记录损坏按 miss 处理
	}
	if meta.URL != url || len(meta.BlobSHA256) != 64 {
		return sourceMeta{}, false
	}
	return meta, true
}

func (m *metaStore) save(meta sourceMeta) error {
	if err := os.MkdirAll(m.root, 0o755); err != nil {
		return ob.Wrapf(err, "create meta dir")
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return ob.Wrapf(err, "encode source meta")
	}
	path := m.path(identity(meta.URL))
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return ob.Wrapf(err, "create temp meta")
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return ob.Wrapf(err, "write temp meta")
	}
	if err := tmp.Close(); err != nil {
		return ob.Wrapf(err, "close temp meta")
	}
	return ob.Wrapf(os.Rename(tmpName, path), "commit source meta")
}
