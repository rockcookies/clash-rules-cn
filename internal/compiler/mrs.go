package compiler

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/netip"
	"slices"

	"github.com/klauspost/compress/zstd"

	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

// CompileMrs 写出 Mihomo .mrs 二进制 ruleset：zstd 流内为 MRSv1 头、行为字节、
// 规则计数、保留扩展长度与版本化主体（domain 位图 / ipcidr 合并区间表）。
// 仅支持 domain 与 ipcidr；相同 IR 总是产出字节一致的结果。
func CompileMrs(ctx context.Context, set rule.Set, w io.Writer) error {
	if err := ctx.Err(); err != nil {
		return ob.Wrapf(err, "compile mrs canceled")
	}
	var behavior byte
	switch set.Behavior {
	case rule.Domain:
		behavior = 0
	case rule.IPCIDR:
		behavior = 1
	default:
		return ob.With("ruleset_id", set.ID).With("behavior", string(set.Behavior)).Errorf("mrs unsupported for behavior")
	}
	var payload bytes.Buffer
	payload.Write([]byte{'M', 'R', 'S', 1})
	payload.WriteByte(behavior)
	writeBE64(&payload, uint64(len(set.Rules)))
	writeBE64(&payload, 0)
	payload.WriteByte(1)
	var bodyErr error
	switch set.Behavior {
	case rule.Domain:
		bodyErr = writeDomainBody(&payload, set)
	case rule.IPCIDR:
		bodyErr = writeIPCIDRBody(&payload, set)
	}
	if bodyErr != nil {
		return bodyErr
	}
	if err := ctx.Err(); err != nil {
		return ob.Wrapf(err, "compile mrs canceled")
	}
	zw, err := zstd.NewWriter(w)
	if err != nil {
		return ob.Wrapf(err, "create zstd writer")
	}
	if _, err := zw.Write(payload.Bytes()); err != nil {
		_ = zw.Close()
		return ob.Wrapf(err, "compress mrs")
	}
	if err := zw.Close(); err != nil {
		return ob.Wrapf(err, "close zstd writer")
	}
	return nil
}

func writeDomainBody(w *bytes.Buffer, set rule.Set) error {
	keys := make([]string, 0, len(set.Rules)*2)
	for _, r := range set.Rules {
		switch r.Kind {
		case rule.ExactDomain:
			keys = append(keys, reverseASCII(r.Value))
		case rule.SuffixDomain:
			rev := reverseASCII(r.Value)
			keys = append(keys, rev, rev+".+")
		case rule.SubdomainOnly:
			keys = append(keys, reverseASCII(r.Value)+".+")
		default:
			return ob.With("ruleset_id", set.ID).With("kind", string(r.Kind)).Errorf("kind not expressible in domain behavior")
		}
	}
	if len(keys) == 0 {
		return ob.With("ruleset_id", set.ID).Errorf("ruleset produced no rules")
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)

	type span struct{ start, end int }
	var leaves, labelBitmap []uint64
	var labels []byte
	nodeID, bitmapIdx := 0, 0
	queue := []span{{0, len(keys)}}
	next := make([]span, 0, len(keys))
	for col := 0; len(queue) > 0; col++ {
		for _, elt := range queue {
			start := elt.start
			if col == len(keys[start]) {
				setBit(&leaves, nodeID)
				start++
			}
			for j := start; j < elt.end; {
				frm := j
				c := keys[j][col]
				for j < elt.end && keys[j][col] == c {
					j++
				}
				next = append(next, span{frm, j})
				labels = append(labels, c)
				bitmapIdx++
			}
			setBit(&labelBitmap, bitmapIdx)
			bitmapIdx++
			nodeID++
		}
		queue, next = next, queue[:0]
	}
	writeBE64(w, uint64(len(leaves)))
	for _, word := range leaves {
		writeBE64(w, word)
	}
	writeBE64(w, uint64(len(labelBitmap)))
	for _, word := range labelBitmap {
		writeBE64(w, word)
	}
	writeBE64(w, uint64(len(labels)))
	_, _ = w.Write(labels)
	return nil
}

func writeIPCIDRBody(w *bytes.Buffer, set rule.Set) error {
	type ipRange struct {
		from netip.Addr
		to   netip.Addr
	}
	ranges := make([]ipRange, 0, len(set.Rules))
	for _, r := range set.Rules {
		if r.Kind != rule.CIDR4 && r.Kind != rule.CIDR6 {
			return ob.With("ruleset_id", set.ID).With("kind", string(r.Kind)).Errorf("kind not expressible in ipcidr behavior")
		}
		p, err := netip.ParsePrefix(r.Value)
		if err != nil {
			return ob.With("ruleset_id", set.ID).Wrapf(err, "parse cidr")
		}
		p = p.Masked()
		ranges = append(ranges, ipRange{from: p.Addr(), to: lastAddr(p)})
	}
	if len(ranges) == 0 {
		return ob.With("ruleset_id", set.ID).Errorf("ruleset produced no rules")
	}
	slices.SortFunc(ranges, func(a, b ipRange) int {
		if c := a.from.Compare(b.from); c != 0 {
			return c
		}
		return b.to.Compare(a.to)
	})
	merged := ranges[:1]
	for _, cur := range ranges[1:] {
		last := &merged[len(merged)-1]
		if cur.from.Compare(last.to) <= 0 || cur.from == last.to.Next() {
			if cur.to.Compare(last.to) > 0 {
				last.to = cur.to
			}
			continue
		}
		merged = append(merged, cur)
	}
	writeBE64(w, uint64(len(merged)))
	for _, r := range merged {
		from := r.from.As16()
		to := r.to.As16()
		_, _ = w.Write(from[:])
		_, _ = w.Write(to[:])
	}
	return nil
}

func lastAddr(p netip.Prefix) netip.Addr {
	host := p.Addr().BitLen() - p.Bits()
	b := p.Addr().AsSlice()
	for i := range host {
		bit := p.Bits() + i
		b[bit/8] |= 1 << (7 - uint(bit%8))
	}
	addr, _ := netip.AddrFromSlice(b)
	return addr
}

func reverseASCII(s string) string {
	b := make([]byte, len(s))
	for i := range len(s) {
		b[i] = s[len(s)-1-i]
	}
	return string(b)
}

func setBit(bm *[]uint64, i int) {
	for i>>6 >= len(*bm) {
		*bm = append(*bm, 0)
	}
	(*bm)[i>>6] |= 1 << (i & 63)
}

func writeBE64(w *bytes.Buffer, v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	_, _ = w.Write(b[:])
}
