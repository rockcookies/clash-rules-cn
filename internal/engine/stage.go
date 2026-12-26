package engine

import (
	"context"
	"os"
	"path/filepath"

	"github.com/rockcookies/clash-rules-cn/internal/compiler"
	"github.com/rockcookies/clash-rules-cn/internal/config"
	"github.com/rockcookies/clash-rules-cn/internal/rule"
)

func stageAndCommit(ctx context.Context, cfg *config.Config, sets []rule.Set, outDir string) error {
	clean := filepath.Clean(outDir)
	if clean == "." || clean == ".." || filepath.Dir(clean) == clean {
		return ob.With("out", outDir).Errorf("refusing unsafe output directory")
	}
	parent := filepath.Dir(clean)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return ob.Wrapf(err, "create output parent")
	}
	stageDir, err := os.MkdirTemp(parent, ".crcn-stage-*")
	if err != nil {
		return ob.Wrapf(err, "create staging dir")
	}
	cleanup := func() { _ = os.RemoveAll(stageDir) }
	if err := os.MkdirAll(filepath.Join(stageDir, "rules"), 0o755); err != nil {
		cleanup()
		return ob.Wrapf(err, "create staging rules dir")
	}
	for _, set := range sets {
		rs := cfg.Rulesets[set.ID]
		for _, format := range rs.Outputs {
			path := filepath.Join(stageDir, "rules", set.ID+"."+artifactExt(format))
			if err := writeArtifact(ctx, format, set, path); err != nil {
				cleanup()
				return err
			}
		}
	}
	if err := os.WriteFile(filepath.Join(stageDir, "README.md"), generateReadme(sets, cfg), 0o644); err != nil {
		cleanup()
		return ob.Wrapf(err, "write readme")
	}
	if err := os.RemoveAll(clean); err != nil {
		cleanup()
		return ob.Wrapf(err, "remove existing output dir")
	}
	if err := os.Rename(stageDir, clean); err != nil {
		cleanup()
		return ob.Wrapf(err, "commit staging dir")
	}
	return nil
}

func writeArtifact(ctx context.Context, format string, set rule.Set, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return ob.Wrapf(err, "create artifact")
	}
	var compileErr error
	switch format {
	case "yaml":
		compileErr = compiler.CompileYAML(ctx, set, f)
	case "text":
		compileErr = compiler.CompileText(ctx, set, f)
	case "mrs":
		compileErr = compiler.CompileMrs(ctx, set, f)
	default:
		compileErr = ob.With("format", format).Errorf("unsupported output format")
	}
	closeErr := f.Close()
	if compileErr != nil {
		return ob.With("artifact", path).Wrapf(compileErr, "compile artifact")
	}
	if closeErr != nil {
		return ob.With("artifact", path).Wrapf(closeErr, "close artifact")
	}
	return nil
}

func artifactExt(format string) string {
	switch format {
	case "yaml":
		return "yaml"
	case "mrs":
		return "mrs"
	default:
		return "list"
	}
}
