package source

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rockcookies/clash-rule-cn/internal/cache"
)

func newLocalFetcher(t *testing.T) *LocalFetcher {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"local", "testdata"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "local", "ok.list"), []byte("example.org\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside.list"), []byte("nope\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "local", "dir.list"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := NewLocal(root, []string{"local", "testdata"}, cache.NewStore(t.TempDir()))
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestLocalFetchAllowed(t *testing.T) {
	f := newLocalFetcher(t)
	res, err := f.Fetch(Ref{ID: "ok", Path: "local/ok.list"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(res.Bytes) != "example.org\n" || res.BlobSHA256 == "" {
		t.Fatalf("res = %+v", res)
	}
}

func TestLocalRejectsOutsideRoot(t *testing.T) {
	f := newLocalFetcher(t)
	for _, p := range []string{"outside.list", "../secret.txt", "local/../secret.txt", "/abs/path", "local/dir.list"} {
		if _, err := f.Fetch(Ref{ID: "x", Path: p}); err == nil {
			t.Fatalf("path %q accepted", p)
		}
	}
}

func TestLocalRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "local"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(root, "local", "link.list")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	f, err := NewLocal(root, []string{"local"}, cache.NewStore(t.TempDir()))
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if _, err := f.Fetch(Ref{ID: "x", Path: "local/link.list"}); err == nil {
		t.Fatal("symlink escape accepted")
	}
}
