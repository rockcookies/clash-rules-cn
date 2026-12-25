package engine

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/samber/oops"
	"golang.org/x/sync/errgroup"

	"github.com/rockcookies/clash-rule-cn/internal/config"
	"github.com/rockcookies/clash-rule-cn/internal/report"
	"github.com/rockcookies/clash-rule-cn/internal/source"
)

// fetchAll 并发获取每个去重后的 source 各一次。Offline 模式在任何拨号前
// 拒绝 HTTP ref。失败时仍返回各 source 的记录，让报告保持可诊断
// （PRD §10.2）。goroutine 只写自己的 slice 槽位；map 在 Wait 之后组装。
func (e *Engine) fetchAll(ctx context.Context) (map[string]source.Resource, []report.SourceFetch, error) {
	ids := sortedSourceIDs(e.cfg)
	resArr := make([]source.Resource, len(ids))
	results := make([]report.SourceFetch, len(ids))

	g, ctx := errgroup.WithContext(ctx)
	for i, id := range ids {
		g.Go(func() error {
			res, rec, err := e.fetchOne(ctx, id)
			results[i] = rec
			if err != nil {
				return fmt.Errorf("source %s: %w", id, err)
			}
			resArr[i] = res
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, results, fmt.Errorf("%w: %w", ErrStageFetch, err)
	}
	resources := make(map[string]source.Resource, len(ids))
	for i, id := range ids {
		resources[id] = resArr[i]
	}
	return resources, results, nil
}

// fetchOne 经由 kind 对应的 fetcher 获取单个 source。
func (e *Engine) fetchOne(ctx context.Context, id string) (source.Resource, report.SourceFetch, error) {
	s := e.cfg.Sources[id]
	var (
		res source.Resource
		err error
	)
	switch s.Kind {
	case "local":
		res, err = e.local.Fetch(source.Ref{ID: id, Kind: source.KindLocal, Path: s.Path, Format: s.Format, Behavior: string(s.Behavior)})
	case "http":
		if e.opts.Offline {
			err = oops.With("source_id", id).Errorf("http source refused in offline mode")
			break
		}
		res, err = e.http.FetchCtx(ctx, source.Ref{ID: id, Kind: source.KindHTTP, URL: s.URL, Format: s.Format, Behavior: string(s.Behavior)})
	default:
		err = oops.With("source_id", id).Errorf("unsupported source kind")
	}
	if err != nil {
		return source.Resource{}, report.SourceFetch{SourceID: id, Status: "error"}, err
	}
	rec := report.SourceFetch{
		SourceID:   id,
		Host:       hostOfSource(s),
		BlobSHA256: res.BlobSHA256,
		Bytes:      int64(len(res.Bytes)),
	}
	switch {
	case s.Kind == "local":
		rec.Status = "local"
	case res.Unchanged:
		rec.Status = "304"
	default:
		rec.Status = "200"
	}
	return res, rec, nil
}

func hostOfSource(s config.Source) string {
	if s.Kind != "http" {
		return ""
	}
	u, err := url.Parse(s.URL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func sortedSourceIDs(cfg config.Config) []string {
	ids := make([]string, 0, len(cfg.Sources))
	for id := range cfg.Sources {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
