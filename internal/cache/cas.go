// Package cache 提供内容寻址的 blob 存储和 source 元数据记录。缓存只用于加速构建；
// 它从来不是 source of truth，每次读取都重新校验 digest（PRD §9.1, F10）。
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"github.com/samber/oops"
)

var ob = oops.In("cache")

// Store 是以某个目录为根的文件系统 CAS。
type Store struct {
	root string
}

// NewStore 返回位于 root（…/blobs）下的 store。目录在首次写入时惰性创建。
func NewStore(root string) *Store {
	return &Store{root: root}
}

// Root 暴露 store 目录（测试和 gc 工具使用）。
func (s *Store) Root() string { return s.root }

func (s *Store) blobPath(digest string) (string, error) {
	if !isDigest(digest) {
		return "", ob.With("digest_prefix", digest[:min(8, len(digest))]).Errorf("invalid digest")
	}
	return filepath.Join(s.root, digest[:2], digest), nil
}

// isLowerHex 判断 c 是否为小写十六进制数字。
func isLowerHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f'
}

func isDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		if !isLowerHex(s[i]) {
			return false
		}
	}
	return true
}

// Put 存储字节并返回其 SHA256 digest。写入经过临时文件 + rename，并发读取者永远不会看到部分内容。
func (s *Store) Put(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	path, err := s.blobPath(digest)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return digest, nil // 内容不可变；已存在
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", ob.Wrapf(err, "create blob dir")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return "", ob.Wrapf(err, "create temp blob")
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // rename 成功后为 no-op
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", ob.Wrapf(err, "write temp blob")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", ob.Wrapf(err, "sync temp blob")
	}
	if err := tmp.Close(); err != nil {
		return "", ob.Wrapf(err, "close temp blob")
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", ob.Wrapf(err, "commit blob")
	}
	return digest, nil
}

// Has 判断 digest 是否存在。
func (s *Store) Has(digest string) bool {
	if path, err := s.blobPath(digest); err == nil {
		_, err := os.Stat(path)
		return err == nil
	}
	return false
}

// Read 校验实际 digest 后返回 blob 字节。不匹配按 miss 处理，而非 panic（PRD §9.2）。
func (s *Store) Read(digest string) ([]byte, error) {
	path, err := s.blobPath(digest)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ob.With("digest_prefix", digest[:8]).Errorf("blob missing")
		}
		return nil, ob.Wrapf(err, "read blob")
	}
	sum := sha256.Sum256(data)
	if actual := hex.EncodeToString(sum[:]); actual != digest {
		// 条目已损坏：删除它，让后续运行走冷路径。
		_ = os.Remove(path)
		return nil, ob.Errorf("blob digest mismatch")
	}
	return data, nil
}

// Prune 删除 keep 不可达的 blob。供 cache gc 使用；未知文件（临时残留）始终删除。
func (s *Store) Prune(keep map[string]struct{}) (removed int, err error) {
	entries, err := os.ReadDir(s.root)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, ob.Wrapf(err, "read store root")
	}
	for _, shard := range entries {
		if !shard.IsDir() || len(shard.Name()) != 2 {
			continue
		}
		shardDir := filepath.Join(s.root, shard.Name())
		blobs, err := os.ReadDir(shardDir)
		if err != nil {
			return removed, ob.Wrapf(err, "read shard")
		}
		for _, b := range blobs {
			if keep != nil {
				if _, ok := keep[b.Name()]; ok && isDigest(b.Name()) {
					continue
				}
			}
			if err := os.Remove(filepath.Join(shardDir, b.Name())); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// FormatDigest 为日志渲染 digest，不回显完整内容。
func FormatDigest(digest string) string {
	if isDigest(digest) {
		return digest[:12]
	}
	return "invalid"
}
