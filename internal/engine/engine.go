// Package engine 编排完整构建：配置预检、基线加载、fetch、parse、process、
// compile、verify 与候选 staging。engine 从不直接 push Git——发布保留在
// 受审脚本中（PRD §10.3, §11）。
package engine

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/rockcookies/clash-rule-cn/internal/cache"
	"github.com/rockcookies/clash-rule-cn/internal/compiler"
	"github.com/rockcookies/clash-rule-cn/internal/config"
	"github.com/rockcookies/clash-rule-cn/internal/parser"
	"github.com/rockcookies/clash-rule-cn/internal/processor"
	"github.com/rockcookies/clash-rule-cn/internal/report"
	"github.com/rockcookies/clash-rule-cn/internal/source"
)

// newHTTPClient 从已校验配置构建加固的 HTTP client。
func newHTTPClient(cfg config.Config) *http.Client {
	return source.NewSafeClient(source.SafeClientOptions{
		AllowHosts:  cfg.Fetch.AllowHosts,
		Timeout:     cfg.Fetch.Timeout.Std(),
		DialTimeout: 10 * time.Second,
	})
}

// Stage sentinel error 供 CLI 将失败映射到退出码（PRD §11.1）。
var (
	// ErrStageConfig 映射到退出码 2：配置/参数问题。
	ErrStageConfig = errors.New("config stage")
	// ErrStageFetch 映射到退出码 3：fetch 问题。
	ErrStageFetch = errors.New("fetch stage")
	// ErrStageParse 映射到退出码 3：parse 问题。
	ErrStageParse = errors.New("parse stage")
	// ErrStageGuard 映射到退出码 4：guardrail/编译/校验。
	ErrStageGuard = errors.New("guard stage")
	// ErrStageWorkspace 映射到退出码 5：workspace I/O。
	ErrStageWorkspace = errors.New("workspace stage")
)

// Options 配置一次运行的 engine 实例。
type Options struct {
	Root          string // 仓库根目录；所有配置路径相对它解析
	CacheDir      string // blob CAS 根目录
	MetaDir       string // source 校验器记录
	EngineVersion string
	Offline       bool
	NoCache       bool   // 忽略 fetch 校验器并复用记录
	Bootstrap     bool   // 允许 bootstrap 基线
	Ruleset       string // 可选的单 ruleset 诊断过滤
}

// Engine 在已加载配置上运行 pipeline。
type Engine struct {
	cfg      config.Config
	opts     Options
	parsers  map[string]parser.Parser
	compiler map[string]compiler.Compiler
	procs    *processor.Registry
	local    *source.LocalFetcher
	http     *source.HTTPFetcher
	cas      *cache.Store
}

// New 组装 engine。Fetcher 按实例构建，no-cache 标志只作用于本次运行。
func New(cfg config.Config, opts Options) (*Engine, error) {
	cas := cache.NewStore(opts.CacheDir)
	local, err := source.NewLocal(opts.Root, []string{"local", "testdata"}, cas)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStageWorkspace, err)
	}
	httpFetcher := source.NewHTTP(source.HTTPOptions{
		Client:      newHTTPClient(cfg),
		CAS:         cas,
		MetaDir:     opts.MetaDir,
		Concurrency: cfg.Fetch.Concurrency,
		PerHost:     cfg.Fetch.PerHost,
		Retries:     cfg.Fetch.Retries,
	})
	if opts.NoCache || opts.Offline {
		httpFetcher.DisableValidators()
	}
	parsers := map[string]parser.Parser{
		string(parser.FormatYAML): parser.NewYAML(),
		string(parser.FormatText): parser.NewText(),
	}
	compilers := map[string]compiler.Compiler{
		string(compiler.FormatYAML): compiler.NewYAML(),
		string(compiler.FormatText): compiler.NewText(),
	}
	procs := processor.NewRegistry()
	for _, p := range processor.Builtins() {
		procs.Register(p)
	}
	return &Engine{
		cfg: cfg, opts: opts,
		parsers: parsers, compiler: compilers, procs: procs,
		local: local, http: httpFetcher, cas: cas,
	}, nil
}

// Close 释放 engine 资源。
func (e *Engine) Close() error {
	return e.local.Close()
}

// Preflight 执行网络请求前的检查：每个引用 source 的 format 均已注册
// （PRD F01, §4.2）。
func (e *Engine) Preflight() error {
	for id, s := range e.cfg.Sources {
		if _, ok := e.parsers[s.Format]; !ok {
			return fmt.Errorf("%w: source %s has unregistered format %s", ErrStageConfig, id, s.Format)
		}
	}
	return nil
}

// runReport 初始化报告骨架。
func (e *Engine) runReport() *report.RunReport {
	return &report.RunReport{DurationsMS: map[string]int64{}}
}
