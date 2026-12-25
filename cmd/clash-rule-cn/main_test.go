package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunUnknownCommand(t *testing.T) {
	if got := run([]string{"bogus"}); got == 0 {
		t.Fatal("unknown command returned 0")
	}
	if got := run(nil); got == 0 {
		t.Fatal("no arguments returned 0")
	}
}

func TestRunSyncMissingConfig(t *testing.T) {
	if got := run([]string{"sync", "--config", filepath.Join(t.TempDir(), "missing.yaml")}); got == 0 {
		t.Fatal("sync with missing config returned 0")
	}
}

func TestRunSyncInlineConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "providers.yaml")
	content := `sources:
  inline:
    entries: ['+.example.com']
rulesets:
  demo:
    behavior: domain
    sources: [inline]
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dist")
	if got := run([]string{"sync", "--config", cfgPath, "--out", out}); got != 0 {
		t.Fatalf("sync returned %d", got)
	}
	if _, err := os.Stat(filepath.Join(out, "providers", "demo.yaml")); err != nil {
		t.Fatalf("output missing: %v", err)
	}
}

func TestVersionCommand(t *testing.T) {
	if got := run([]string{"version"}); got != 0 {
		t.Fatalf("version returned %d", got)
	}
}
