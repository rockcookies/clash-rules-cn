package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rockcookies/clash-rule-cn/internal/config"
	"github.com/rockcookies/clash-rule-cn/internal/validation"
)

func fixtureConfig(domainList, cidrList string) string {
	return `
version: 1
fetch:
  concurrency: 2
  per_host: 1
  timeout: 5s
  retries: 0
  max_source_bytes: 1048576
  max_total_bytes: 4194304
  allow_hosts: []
  allow_stale: false
cache:
  max_bytes: 16777216
  max_age: 24h
validation:
  max_drop_ratio: 0.20
  max_growth_ratio: 1.00
  reject_empty: true
  max_invalid_rules: 0
  deletion_requires_approval: true
sources:
  fixture-domains:
    kind: local
    path: local/domains.list
    format: text
    behavior: domain
    required: true
    min_rules: 1
  fixture-cidr:
    kind: local
    path: local/cidr.list
    format: text
    behavior: ipcidr
    required: true
    min_rules: 1
rulesets:
  test-domains:
    behavior: domain
    inputs: [{source: fixture-domains}]
    processors: [{type: normalize}, {type: dedup}]
    outputs: [yaml, text]
    min_rules: 1
  test-cidr:
    behavior: ipcidr
    inputs: [{source: fixture-cidr}]
    processors: [{type: normalize}, {type: dedup}]
    outputs: [yaml, text]
    min_rules: 1
` + domainList + cidrList
}

func writeRepo(t *testing.T, domains, cidrs string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "local"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "local", "domains.list"), []byte(domains), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "local", "cidr.list"), []byte(cidrs), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func newTestEngine(t *testing.T, root, domains, cidrs string) *Engine {
	t.Helper()
	cfg, err := config.Decode(strings.NewReader(fixtureConfig("", "")))
	if err != nil {
		t.Fatalf("config decode: %v", err)
	}
	_ = domains
	_ = cidrs
	e, err := New(cfg, Options{
		Root:          root,
		CacheDir:      filepath.Join(t.TempDir(), "blobs"),
		MetaDir:       filepath.Join(t.TempDir(), "meta"),
		EngineVersion: "test",
		Bootstrap:     true,
	})
	if err != nil {
		t.Fatalf("engine new: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func writeBootstrap(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, validation.BootstrapFile), []byte(validation.BootstrapSentinel), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSyncBootstrapThenNoChange(t *testing.T) {
	const domains = "Example.ORG\n+.example.net\n.only-subdomains.example\n"
	const cidrs = "192.0.2.0/25\n192.0.2.128/25\n2001:db8::/32\n"
	root := writeRepo(t, domains, cidrs)
	e := newTestEngine(t, root, domains, cidrs)
	ctx := context.Background()

	baseline := filepath.Join(root, "baseline-a")
	writeBootstrap(t, baseline)
	outA := filepath.Join(root, "out-a")
	reportA := filepath.Join(root, "report-a.json")

	rep, res, err := e.RunSync(ctx, baseline, outA, reportA)
	if err != nil {
		t.Fatalf("bootstrap sync: %v", err)
	}
	if !res.PublishChanged {
		t.Fatal("bootstrap sync should mark publish_changed")
	}
	if _, err := validation.VerifySnapshot(outA); err != nil {
		t.Fatalf("snapshot verify: %v", err)
	}
	// Bootstrap 基线内容就是 sentinel，所以 release id 必须存在。
	if res.ReleaseID == "" {
		t.Fatal("missing release id")
	}
	_ = rep

	// 第二次 sync 以上一次快照为基线：预期无变化。
	rep2, res2, err := e.RunSync(ctx, outA, filepath.Join(root, "out-b"), filepath.Join(root, "report-b.json"))
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if res2.PublishChanged {
		t.Fatalf("no-change sync marked publish_changed: %+v", rep2)
	}
	sameRules(t, filepath.Join(outA, "rules"), filepath.Join(root, "out-b", "rules"))
}

func sameRules(t *testing.T, a, b string) {
	t.Helper()
	entriesA, err := os.ReadDir(a)
	if err != nil {
		t.Fatal(err)
	}
	entriesB, err := os.ReadDir(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesA) != len(entriesB) {
		t.Fatalf("file count differs: %d vs %d", len(entriesA), len(entriesB))
	}
	for _, ea := range entriesA {
		da, err := os.ReadFile(filepath.Join(a, ea.Name()))
		if err != nil {
			t.Fatal(err)
		}
		db, err := os.ReadFile(filepath.Join(b, ea.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if string(da) != string(db) {
			t.Fatalf("file %s differs between runs", ea.Name())
		}
	}
}

func TestSyncRejectsBootstrapWithoutFlag(t *testing.T) {
	root := writeRepo(t, "example.org\n", "192.0.2.0/24\n")
	cfg, err := config.Decode(strings.NewReader(fixtureConfig("", "")))
	if err != nil {
		t.Fatalf("config decode: %v", err)
	}
	e, err := New(cfg, Options{
		Root:      root,
		CacheDir:  filepath.Join(t.TempDir(), "blobs"),
		MetaDir:   filepath.Join(t.TempDir(), "meta"),
		Bootstrap: false,
	})
	if err != nil {
		t.Fatalf("engine new: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	baseline := filepath.Join(root, "baseline")
	writeBootstrap(t, baseline)
	_, _, err = e.RunSync(context.Background(), baseline, filepath.Join(root, "out"), "")
	if err == nil || !strings.Contains(err.Error(), "--bootstrap") {
		t.Fatalf("bootstrap guard not enforced: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "out")); err == nil {
		t.Fatal("out created despite failure")
	}
}

func TestSyncDropGuardrail(t *testing.T) {
	root := writeRepo(t, "example.org\nexample.net\nexample.com\nexample.dev\nexample.io\n", "192.0.2.0/24\n")
	e := newTestEngine(t, root, "", "")
	ctx := context.Background()

	baseline := filepath.Join(root, "baseline")
	writeBootstrap(t, baseline)
	outA := filepath.Join(root, "out-a")
	if _, _, err := e.RunSync(ctx, baseline, outA, ""); err != nil {
		t.Fatalf("bootstrap sync: %v", err)
	}

	// 把 domain 源缩减到低于 20% 丢弃阈值。
	if err := os.WriteFile(filepath.Join(root, "local", "domains.list"), []byte("example.org\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e2 := newTestEngine(t, root, "", "")
	_, _, err := e2.RunSync(ctx, outA, filepath.Join(root, "out-c"), "")
	if err == nil || !strings.Contains(err.Error(), "dropped") {
		t.Fatalf("drop guardrail not enforced: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "out-c")); err == nil {
		t.Fatal("out created despite guardrail rejection")
	}
}

func TestSyncSourceMinRules(t *testing.T) {
	root := writeRepo(t, "example.org\n", "192.0.2.0/24\n")
	// min_rules: 1 已满足；现在把源置空触发它。
	if err := os.WriteFile(filepath.Join(root, "local", "domains.list"), []byte("# only a comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e2 := newTestEngine(t, root, "", "")
	baseline := filepath.Join(root, "baseline")
	writeBootstrap(t, baseline)
	_, _, err := e2.RunSync(context.Background(), baseline, filepath.Join(root, "out"), "")
	if err == nil || !strings.Contains(err.Error(), "min_rules") {
		t.Fatalf("source min_rules not enforced: %v", err)
	}
}

func TestSyncOutMustNotExist(t *testing.T) {
	root := writeRepo(t, "example.org\n", "192.0.2.0/24\n")
	e := newTestEngine(t, root, "", "")
	baseline := filepath.Join(root, "baseline")
	writeBootstrap(t, baseline)
	out := filepath.Join(root, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.RunSync(context.Background(), baseline, out, "")
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing out not rejected: %v", err)
	}
}
