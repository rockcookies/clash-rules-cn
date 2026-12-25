package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/samber/oops"
	"go.yaml.in/yaml/v3"
)

// ErrInvalid 标记映射到 CLI 退出码 2 的配置问题（PRD §11.1）。
var ErrInvalid = errors.New("invalid config")

var ob = oops.In("config")

// idPattern 是 source 与 ruleset 的固定标识符契约。
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Decode 读取并严格校验一份配置文档。
func Decode(r io.Reader) (Config, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxConfigBytes+1))
	if err != nil {
		return Config{}, ob.Wrapf(err, "read config")
	}
	if len(data) > MaxConfigBytes {
		return Config{}, ob.With("max_bytes", MaxConfigBytes).Errorf("config exceeds byte budget")
	}

	// Node 预扫描：预算加上 alias/anchor/merge 拒绝，这些是 KnownFields
	// 覆盖不了的（PRD §4.2）。
	dec := yaml.NewDecoder(bytesReader(data))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		return Config{}, withInvalid(ob.Wrapf(err, "decode config yaml"))
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return Config{}, withInvalid(ob.Errorf("only one yaml document is supported"))
	}
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = *root.Content[0]
	}
	if err := checkNode(&root, 1); err != nil {
		return Config{}, withInvalid(err)
	}

	var cfg Config
	strict := yaml.NewDecoder(bytesReader(data))
	strict.KnownFields(true)
	if err := strict.Decode(&cfg); err != nil {
		return Config{}, withInvalid(ob.Wrapf(err, "decode config"))
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// checkNode 强制深度、节点数与 alias/anchor/merge 限制。
func checkNode(n *yaml.Node, depth int) error {
	if n == nil {
		return nil
	}
	if depth > MaxDepth {
		return ob.With("depth", depth).Errorf("config nesting exceeds depth budget")
	}
	visited := 0
	var walk func(n *yaml.Node) error
	walk = func(n *yaml.Node) error {
		visited++
		if visited > MaxNodes {
			return ob.Errorf("config exceeds node budget")
		}
		if n.Alias != nil || n.Anchor != "" {
			return ob.Errorf("config yaml aliases and anchors are not supported")
		}
		if n.Tag == "!!merge" {
			return ob.Errorf("config yaml merge keys are not supported")
		}
		for _, c := range n.Content {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(n)
}

func withInvalid(err error) error {
	return fmt.Errorf("%w: %w", ErrInvalid, err)
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }
