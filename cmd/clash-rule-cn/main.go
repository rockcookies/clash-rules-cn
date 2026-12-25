// Command clash-rule-cn 聚合、转换 Clash/Mihomo rule provider。
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/rockcookies/clash-rules-cn/internal/config"
	"github.com/rockcookies/clash-rules-cn/internal/engine"
)

// version 在 release 构建时经 -ldflags 注入。
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return 1
	}
	switch args[0] {
	case "version":
		fmt.Println(version)
		return 0
	case "sync":
		return runSync(args[1:])
	case "-h", "--help", "help":
		usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", args[0])
		usage()
		return 1
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: clash-rule-cn <version|sync>")
	fmt.Fprintln(os.Stderr, "  sync [--config providers.yaml] [--out dist]")
}

func runSync(args []string) int {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	configPath := fs.String("config", "providers.yaml", "config file path")
	out := fs.String("out", "dist", "output directory")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "unexpected arguments: %v\n", fs.Args())
		return 1
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if err := engine.Run(ctx, cfg, engine.Options{OutDir: *out}); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	slog.InfoContext(ctx, "sync complete", slog.String("out", *out))
	return 0
}
