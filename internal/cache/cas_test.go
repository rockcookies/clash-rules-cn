package cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPutReadRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	data := []byte("raw provider content")
	digest, err := s.Put(data)
	if err != nil {
		t.Fatalf("Put error: %v", err)
	}
	if len(digest) != 64 {
		t.Fatalf("digest = %s", digest)
	}
	got, err := s.Read(digest)
	if err != nil {
		t.Fatalf("Read error: %v", err)
	}
	if string(got) != string(data) {
		t.Fatal("round trip mismatch")
	}
	if !s.Has(digest) {
		t.Fatal("Has should be true")
	}
}

func TestReadCorruptedIsMiss(t *testing.T) {
	s := NewStore(t.TempDir())
	digest, err := s.Put([]byte("content"))
	if err != nil {
		t.Fatalf("Put error: %v", err)
	}
	path, err := s.blobPath(digest)
	if err != nil {
		t.Fatalf("blobPath error: %v", err)
	}
	if err := os.WriteFile(path, []byte("tampered"), 0o644); err != nil {
		t.Fatalf("tamper error: %v", err)
	}
	if _, err := s.Read(digest); err == nil {
		t.Fatal("corrupted blob accepted")
	}
	if s.Has(digest) {
		t.Fatal("corrupted blob should be removed")
	}
}

func TestInvalidDigestRejected(t *testing.T) {
	s := NewStore(t.TempDir())
	for _, bad := range []string{"", "short", strings.Repeat("G", 64), "../../etc/passwd"} {
		if _, err := s.Read(bad); err == nil {
			t.Fatalf("digest %q accepted", bad)
		}
		if _, err := s.Put(nil); err != nil {
			t.Fatalf("Put(nil) failed: %v", err)
		}
	}
}

func TestPruneKeepsReachable(t *testing.T) {
	s := NewStore(t.TempDir())
	d1, _ := s.Put([]byte("one"))
	d2, _ := s.Put([]byte("two"))
	removed, err := s.Prune(map[string]struct{}{d1: {}})
	if err != nil {
		t.Fatalf("Prune error: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if !s.Has(d1) || s.Has(d2) {
		t.Fatal("prune kept wrong blobs")
	}
}

func TestBlobLayout(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "v1", "blobs"))
	digest, err := s.Put([]byte("x"))
	if err != nil {
		t.Fatalf("Put error: %v", err)
	}
	want := filepath.Join(s.root, digest[:2], digest)
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("blob layout wrong: %v", err)
	}
}
