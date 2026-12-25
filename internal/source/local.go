package source

import (
	"io"
	"os"
	"path"
	"strings"

	"github.com/rockcookies/clash-rule-cn/internal/cache"
)

// LocalFetcher 读取 repo 根下显式 allowlist 根内的文件。os.Root 保证不会发生路径穿越或
// symlink 逃逸（ADR-003）；只接受普通文件。
type LocalFetcher struct {
	root      *os.Root
	allowDirs []string // 相对 repo 根的路径，以斜杠分隔
	cas       *cache.Store
}

// NewLocal 打开 repo 根以进行受限访问。allowDirs 是相对 repo 根的根目录
// （如 "local"、"testdata"），任何路径都不得解析到这些目录之外。
func NewLocal(repoRoot string, allowDirs []string, cas *cache.Store) (*LocalFetcher, error) {
	root, err := os.OpenRoot(repoRoot)
	if err != nil {
		return nil, ob.Wrapf(err, "open repo root")
	}
	return &LocalFetcher{root: root, allowDirs: allowDirs, cas: cas}, nil
}

// Close 释放根目录句柄。
func (l *LocalFetcher) Close() error {
	return l.root.Close()
}

// Fetch 读取一个本地 ref，校验其始终位于 allowlist 根之内。
func (l *LocalFetcher) Fetch(ref Ref) (Resource, error) {
	clean := path.Clean(ref.Path)
	if path.IsAbs(clean) || !inAllowedDir(clean, l.allowDirs) {
		return Resource{}, ob.With("source_id", ref.ID).Errorf("local path outside allowed roots")
	}
	f, err := l.root.Open(clean)
	if err != nil {
		return Resource{}, ob.With("source_id", ref.ID).Wrapf(err, "open local source")
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return Resource{}, ob.With("source_id", ref.ID).Wrapf(err, "stat local source")
	}
	if !st.Mode().IsRegular() {
		return Resource{}, ob.With("source_id", ref.ID).Errorf("local source must be a regular file")
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return Resource{}, ob.With("source_id", ref.ID).Wrapf(err, "read local source")
	}
	digest, err := l.cas.Put(data)
	if err != nil {
		return Resource{}, ob.With("source_id", ref.ID).Wrapf(err, "store local blob")
	}
	return Resource{Ref: ref, BlobSHA256: digest, Bytes: data}, nil
}

func inAllowedDir(clean string, allowDirs []string) bool {
	for _, dir := range allowDirs {
		if clean == dir || strings.HasPrefix(clean, dir+"/") {
			return true
		}
	}
	return false
}
