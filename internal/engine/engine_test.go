package engine

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rockcookies/clash-rules-cn/internal/config"
)

func inlineConfig() *config.Config {
	return &config.Config{
		Sources: map[string]config.Source{
			"inline": {Entries: []string{"Example.ORG", "example.org", "+.example.net", ".sub.example", "bad domain!", "+.loyalsoldier.example"}},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {
				Behavior: "domain",
				Sources:  []string{"inline"},
				Exclude:  []string{"example.net"},
				Outputs:  []string{"yaml", "text"},
			},
		},
	}
}

func mustValidate(t *testing.T, cfg *config.Config) *config.Config {
	t.Helper()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validate: %v", err)
	}
	return cfg
}

func TestRunInlineEndToEnd(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, inlineConfig()), Options{OutDir: out}); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	yamlOut, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	textOut, err := os.ReadFile(filepath.Join(out, "rules", "demo.list"))
	if err != nil {
		t.Fatalf("read text: %v", err)
	}
	wantLines := []string{"example.org", ".sub.example", "+.loyalsoldier.example"}
	for _, want := range wantLines {
		if !strings.Contains(string(yamlOut), want) {
			t.Fatalf("yaml missing %q:\n%s", want, yamlOut)
		}
		if !strings.Contains(string(textOut), want) {
			t.Fatalf("text missing %q:\n%s", want, textOut)
		}
	}
	if strings.Contains(string(yamlOut), "example.net") {
		t.Fatalf("excluded domain leaked:\n%s", yamlOut)
	}
	if strings.Count(string(textOut), "example.org") != 1 {
		t.Fatalf("dedup failed:\n%s", textOut)
	}
	readme, err := os.ReadFile(filepath.Join(out, "README.md"))
	if err != nil {
		t.Fatalf("read readme: %v", err)
	}
	if !strings.Contains(string(readme), "demo") {
		t.Fatalf("readme missing ruleset:\n%s", readme)
	}
	if !strings.Contains(string(readme), "/meta/rules/") {
		t.Fatalf("readme missing meta/rules URL:\n%s", readme)
	}
	if _, err := os.Stat(filepath.Join(out, "providers")); err == nil {
		t.Fatal("providers directory should not be generated")
	}
	for _, absent := range []string{"manifest.json", "SHA256SUMS"} {
		if _, err := os.Stat(filepath.Join(out, absent)); err == nil {
			t.Fatalf("%s should not be generated", absent)
		}
	}
}

func TestRunReplacesExistingOutDir(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, inlineConfig()), Options{OutDir: out}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"inline": {Entries: []string{"+.new.example"}},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {Behavior: "domain", Sources: []string{"inline"}, Outputs: []string{"yaml"}},
		},
	}
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	if !strings.Contains(string(data), "+.new.example") || strings.Contains(string(data), "example.org") {
		t.Fatalf("out dir not replaced:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(out, "rules", "demo.list")); err == nil {
		t.Fatal("stale .list file survived replacement")
	}
}

func TestRunEmptyRulesetFailsAndKeepsOldOutDir(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, inlineConfig()), Options{OutDir: out}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	before, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	bad := &config.Config{
		Sources: map[string]config.Source{
			"inline": {Entries: []string{"bad domain!", "https://nope"}},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {Behavior: "domain", Sources: []string{"inline"}, Outputs: []string{"yaml", "text"}},
		},
	}
	if err := Run(t.Context(), mustValidate(t, bad), Options{OutDir: out}); err == nil {
		t.Fatal("empty ruleset accepted")
	}
	after, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatalf("old output damaged: %v", err)
	}
	if string(before) != string(after) {
		t.Fatal("old output modified despite failure")
	}
}

func TestRunHTTPRemoteSource(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("payload:\n  - '+.remote.example'\n  - 'inline.example'\n  - 'bad value!'\n"))
	}))
	defer srv.Close()

	cfg := &config.Config{
		Sources: map[string]config.Source{
			"remote": {URL: srv.URL, Parser: "yaml"},
			"local":  {Entries: []string{"inline.example", "+.local.example"}},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {Behavior: "domain", Sources: []string{"remote", "local"}},
		},
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("remote calls = %d, want 1", calls.Load())
	}
	data, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+.remote.example", "inline.example", "+.local.example"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q in:\n%s", want, data)
		}
	}
	if strings.Count(string(data), "inline.example") != 1 {
		t.Fatalf("duplicate across sources not deduped:\n%s", data)
	}
}

func TestRunRemoteFailureKeepsOldOutDir(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, inlineConfig()), Options{OutDir: out}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	before, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"remote": {URL: srv.URL, Parser: "yaml"},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {Behavior: "domain", Sources: []string{"remote"}, Outputs: []string{"yaml", "text"}},
		},
	}
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err == nil {
		t.Fatal("remote 500 accepted")
	}
	after, err := os.ReadFile(filepath.Join(out, "rules", "demo.yaml"))
	if err != nil {
		t.Fatalf("old output damaged: %v", err)
	}
	if string(before) != string(after) {
		t.Fatal("old output modified despite remote failure")
	}
}

func TestRunUnknownParserFailsBeforeFetch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("payload:\n  - example.org\n"))
	}))
	defer srv.Close()
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"remote": {URL: srv.URL, Parser: "bogus"},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {Behavior: "domain", Sources: []string{"remote"}},
		},
	}
	out := filepath.Join(t.TempDir(), "dist")
	err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out})
	if err == nil || !strings.Contains(err.Error(), "unknown parser") {
		t.Fatalf("unknown parser error = %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("fetch called %d times before parser validation", calls.Load())
	}
	if _, statErr := os.Stat(out); statErr == nil {
		t.Fatal("out created despite unknown parser")
	}
}

func TestRunIPCIDRParseOption(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("# cidrs\n192.0.2.0/24\nnot-a-cidr\n2001:db8::/32\n"))
	}))
	defer srv.Close()
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"remote": {URL: srv.URL, Parser: "cidr"},
		},
		Rulesets: map[string]config.Ruleset{
			"cn-ip": {Behavior: "ipcidr", Sources: []string{"remote"}},
		},
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "rules", "cn-ip.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "192.0.2.0/24") || !strings.Contains(string(data), "2001:db8::/32") {
		t.Fatalf("cidr output = %s", data)
	}
	if strings.Contains(string(data), "not-a-cidr") {
		t.Fatalf("non-cidr leaked: %s", data)
	}
}

func TestRunMrsOutput(t *testing.T) {
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"inline": {Entries: []string{"+.example.com", "192.0.2.0/24"}},
		},
		Rulesets: map[string]config.Ruleset{
			"domains": {Behavior: "domain", Sources: []string{"inline"}, Outputs: []string{"yaml", "text", "mrs"}},
			"cidrs":   {Behavior: "ipcidr", Sources: []string{"inline"}, Outputs: []string{"mrs"}},
		},
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	for _, name := range []string{"rules/domains.mrs", "rules/cidrs.mrs"} {
		info, err := os.Stat(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
		if info.Size() == 0 {
			t.Fatalf("%s is empty", name)
		}
	}
}

func TestRunCanonicalizesDomainRules(t *testing.T) {
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"inline": {Entries: []string{"+.example.com", "sub.example.com", "example.com", ".example.com", "other.net"}},
		},
		Rulesets: map[string]config.Ruleset{
			"demo": {Behavior: "domain", Sources: []string{"inline"}, Outputs: []string{"yaml", "text"}},
		},
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "rules", "demo.list"))
	if err != nil {
		t.Fatal(err)
	}
	want := "other.net\n+.example.com\n"
	if string(data) != want {
		t.Fatalf("canonicalized text = %q, want %q", data, want)
	}
}

func TestRunClassicalPreservesOrder(t *testing.T) {
	cfg := &config.Config{
		Sources: map[string]config.Source{
			"inline": {Entries: []string{"DOMAIN-SUFFIX,example.org", "IP-CIDR,192.0.2.0/24,no-resolve", "DOMAIN,api.example.org"}},
		},
		Rulesets: map[string]config.Ruleset{
			"classic": {Behavior: "classical", Sources: []string{"inline"}, Outputs: []string{"text"}},
		},
	}
	out := filepath.Join(t.TempDir(), "dist")
	if err := Run(t.Context(), mustValidate(t, cfg), Options{OutDir: out}); err != nil {
		t.Fatalf("Run error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "rules", "classic.list"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DOMAIN-SUFFIX,example.org\nIP-CIDR,192.0.2.0/24,no-resolve\nDOMAIN,api.example.org\n"
	if string(data) != want {
		t.Fatalf("classical order changed:\n%s", data)
	}
}
