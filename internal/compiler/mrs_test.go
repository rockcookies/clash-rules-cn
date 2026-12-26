package compiler

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

// Golden .mrs fixtures in testdata/golden are generated from CompileMrs output
// and lock its deterministic bytes. Official mihomo binary cross-check was not
// performed.
const (
	mrsMagicDomain = byte(0)
	mrsMagicIPCIDR = byte(1)
)

type decodedMrs struct {
	behavior    byte
	count       int64
	extra       int64
	version     byte
	leaves      []uint64
	labelBitmap []uint64
	labels      []byte
	ranges      [][2][16]byte
}

func decodeMrs(t *testing.T, raw []byte) decodedMrs {
	t.Helper()
	zr, err := zstd.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer zr.Close()
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("zstd decompress: %v", err)
	}
	if len(data) < 22 {
		t.Fatalf("uncompressed payload too short: %d", len(data))
	}
	if !bytes.Equal(data[:4], []byte{'M', 'R', 'S', 1}) {
		t.Fatalf("bad magic: %v", data[:4])
	}
	out := decodedMrs{
		behavior: data[4],
		count:    int64(binary.BigEndian.Uint64(data[5:13])),
		extra:    int64(binary.BigEndian.Uint64(data[13:21])),
		version:  data[21],
	}
	body := data[22:]
	switch out.behavior {
	case mrsMagicDomain:
		var off int
		readU64s := func() []uint64 {
			if off+8 > len(body) {
				t.Fatalf("truncated length at %d", off)
			}
			n := int(int64(binary.BigEndian.Uint64(body[off : off+8])))
			off += 8
			if n < 1 || off+n*8 > len(body) {
				t.Fatalf("invalid u64 array length %d at %d", n, off)
			}
			words := make([]uint64, n)
			for i := range words {
				words[i] = binary.BigEndian.Uint64(body[off : off+8])
				off += 8
			}
			return words
		}
		out.leaves = readU64s()
		out.labelBitmap = readU64s()
		if off+8 > len(body) {
			t.Fatalf("truncated labels length at %d", off)
		}
		n := int(int64(binary.BigEndian.Uint64(body[off : off+8])))
		off += 8
		if n < 1 || off+n != len(body) {
			t.Fatalf("invalid labels length %d at %d (body %d)", n, off, len(body))
		}
		out.labels = body[off : off+n]
	case mrsMagicIPCIDR:
		if len(body) < 8 {
			t.Fatalf("truncated ipcidr body")
		}
		n := int(int64(binary.BigEndian.Uint64(body[:8])))
		body = body[8:]
		if n < 1 || len(body) != n*32 {
			t.Fatalf("ipcidr body length %d does not match %d ranges", len(body), n)
		}
		out.ranges = make([][2][16]byte, n)
		for i := range n {
			copy(out.ranges[i][0][:], body[i*32:i*32+16])
			copy(out.ranges[i][1][:], body[i*32+16:i*32+32])
		}
	default:
		t.Fatalf("unexpected behavior byte %d", out.behavior)
	}
	return out
}

func TestGoldenMrs(t *testing.T) {
	for _, tc := range goldenCases() {
		if tc.set.Behavior == rule.Classical {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := CompileMrs(t.Context(), tc.set, &buf); err != nil {
				t.Fatalf("CompileMrs error: %v", err)
			}
			path := filepath.Join("testdata", "golden", tc.name+".mrs")
			if *update {
				if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
					t.Fatalf("write golden: %v", err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run go test -update once): %v", err)
			}
			if !bytes.Equal(buf.Bytes(), want) {
				t.Fatalf("mrs differs from golden %s (%d vs %d bytes)", path, buf.Len(), len(want))
			}
		})
	}
}

func TestCompileMrsHeaderAndStructure(t *testing.T) {
	domainSet := rule.Set{
		ID:       "cn-direct",
		Behavior: rule.Domain,
		Rules: []rule.Rule{
			{Kind: rule.SuffixDomain, Value: "example.net"},
			{Kind: rule.ExactDomain, Value: "example.org"},
			{Kind: rule.SubdomainOnly, Value: "only-subdomains.example"},
		},
	}
	var buf bytes.Buffer
	if err := CompileMrs(t.Context(), domainSet, &buf); err != nil {
		t.Fatalf("CompileMrs error: %v", err)
	}
	got := decodeMrs(t, buf.Bytes())
	if got.behavior != mrsMagicDomain || got.count != 3 || got.extra != 0 || got.version != 1 {
		t.Fatalf("header = %+v", got)
	}
	if len(got.leaves) == 0 || len(got.labelBitmap) == 0 || len(got.labels) == 0 {
		t.Fatalf("empty domain arrays: %+v", got)
	}

	ipSet := rule.Set{
		ID:       "cn-ip",
		Behavior: rule.IPCIDR,
		Rules: []rule.Rule{
			{Kind: rule.CIDR4, Value: "192.0.2.0/24"},
			{Kind: rule.CIDR6, Value: "2001:db8::/32"},
		},
	}
	buf.Reset()
	if err := CompileMrs(t.Context(), ipSet, &buf); err != nil {
		t.Fatalf("CompileMrs error: %v", err)
	}
	got = decodeMrs(t, buf.Bytes())
	if got.behavior != mrsMagicIPCIDR || got.count != 2 || got.extra != 0 || got.version != 1 {
		t.Fatalf("header = %+v", got)
	}
	if len(got.ranges) != 2 {
		t.Fatalf("ranges = %d, want 2", len(got.ranges))
	}
}

func TestCompileMrsDomainSingleRuleLayout(t *testing.T) {
	set := rule.Set{
		ID:       "single",
		Behavior: rule.Domain,
		Rules:    []rule.Rule{{Kind: rule.ExactDomain, Value: "a.cn"}},
	}
	var buf bytes.Buffer
	if err := CompileMrs(t.Context(), set, &buf); err != nil {
		t.Fatalf("CompileMrs error: %v", err)
	}
	got := decodeMrs(t, buf.Bytes())
	if got.count != 1 {
		t.Fatalf("count = %d, want 1", got.count)
	}
	if string(got.labels) != "nc.a" {
		t.Fatalf("labels = %q, want nc.a", got.labels)
	}
	if len(got.leaves) != 1 || got.leaves[0] != 1<<4 {
		t.Fatalf("leaves = %v, want [16]", got.leaves)
	}
	if len(got.labelBitmap) != 1 || got.labelBitmap[0] != 0b1_1010_1010 {
		t.Fatalf("labelBitmap = %v, want [0x1aa]", got.labelBitmap)
	}
}

func TestCompileMrsIPCIDRMergesRanges(t *testing.T) {
	set := rule.Set{
		ID:       "merged",
		Behavior: rule.IPCIDR,
		Rules: []rule.Rule{
			{Kind: rule.CIDR4, Value: "10.0.0.0/24"},
			{Kind: rule.CIDR4, Value: "10.0.1.0/24"},
			{Kind: rule.CIDR4, Value: "10.0.0.128/25"},
			{Kind: rule.CIDR4, Value: "10.0.2.0/24"},
			{Kind: rule.CIDR6, Value: "2001:db8::/33"},
			{Kind: rule.CIDR6, Value: "2001:db8:8000::/33"},
		},
	}
	var buf bytes.Buffer
	if err := CompileMrs(t.Context(), set, &buf); err != nil {
		t.Fatalf("CompileMrs error: %v", err)
	}
	got := decodeMrs(t, buf.Bytes())
	if got.count != 6 {
		t.Fatalf("count = %d, want input rule count 6", got.count)
	}
	if len(got.ranges) != 2 {
		t.Fatalf("ranges = %d, want 2 (merged v4 interval + merged v6 interval)", len(got.ranges))
	}
	wantV4From := netip.MustParseAddr("10.0.0.0").As16()
	wantV4To := netip.MustParseAddr("10.0.2.255").As16()
	if got.ranges[0][0] != wantV4From || got.ranges[0][1] != wantV4To {
		t.Fatalf("v4 range = %x - %x", got.ranges[0][0], got.ranges[0][1])
	}
	wantV6From := netip.MustParseAddr("2001:db8::").As16()
	wantV6To := netip.MustParseAddr("2001:db8:ffff:ffff:ffff:ffff:ffff:ffff").As16()
	if got.ranges[1][0] != wantV6From || got.ranges[1][1] != wantV6To {
		t.Fatalf("v6 range = %x - %x", got.ranges[1][0], got.ranges[1][1])
	}
}

func TestCompileMrsDeterministic(t *testing.T) {
	for _, tc := range goldenCases() {
		if tc.set.Behavior == rule.Classical {
			continue
		}
		var a, b bytes.Buffer
		if err := CompileMrs(t.Context(), tc.set, &a); err != nil {
			t.Fatalf("CompileMrs error: %v", err)
		}
		if err := CompileMrs(t.Context(), tc.set, &b); err != nil {
			t.Fatalf("CompileMrs error: %v", err)
		}
		if !bytes.Equal(a.Bytes(), b.Bytes()) {
			t.Fatalf("%s: repeated compile is not byte-identical", tc.name)
		}
		reordered := tc.set
		reordered.Rules = make([]rule.Rule, len(tc.set.Rules))
		for i, r := range tc.set.Rules {
			reordered.Rules[len(tc.set.Rules)-1-i] = r
		}
		var c bytes.Buffer
		if err := CompileMrs(t.Context(), reordered, &c); err != nil {
			t.Fatalf("CompileMrs error: %v", err)
		}
		if !bytes.Equal(a.Bytes(), c.Bytes()) {
			t.Fatalf("%s: rule order changed mrs output", tc.name)
		}
	}
}

func TestCompileMrsRejectsUnsupportedBehavior(t *testing.T) {
	classical := rule.Set{
		ID:       "mixed",
		Behavior: rule.Classical,
		Rules:    []rule.Rule{{Kind: rule.SuffixDomain, Value: "example.com"}},
	}
	var buf bytes.Buffer
	if err := CompileMrs(t.Context(), classical, &buf); err == nil {
		t.Fatal("classical accepted by CompileMrs")
	}
}

func TestCompileMrsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	set := rule.Set{ID: "demo", Behavior: rule.Domain, Rules: []rule.Rule{{Kind: rule.SuffixDomain, Value: "example.com"}}}
	var buf bytes.Buffer
	if err := CompileMrs(ctx, set, &buf); err == nil {
		t.Fatal("canceled context accepted")
	}
}
