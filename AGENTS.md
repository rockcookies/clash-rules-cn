# clash-rule-cn 开发指引

面向中国网络场景的 Clash/Mihomo Rule Provider 聚合、转换及分发工具。

## Source of Truth

- 配置 schema 以 `internal/config` 与根目录 `providers.yaml` 为准；行为与安全契约以代码、测试和 `README.md` 为准。
- 不猜测源格式、校验结果、许可证、依赖版本或 Action SHA；实际验证后记录。
- 源输入分为 `url` 远程源（必须显式指定 `parser`：`yaml`/`text`/`cidr`，无默认模式）与 `entries` 内联自定义规则源；自定义规则直接写在 `providers.yaml`，不再使用本地规则文件。
- 规则产物发布到 `meta` 分支（`rules/<ruleset-id>.yaml|.list|.mrs` + 简单 `README.md`），订阅 URL 示例见 `README.md`。

## 工作纪律

- 使用中文项目文档、专业术语保留英文。
- 错误处理统一 samber/oops：有 error 的包用 `var ob = oops.In("<pkg>")`，低基数消息，变量数据进 `.With()` 不进消息。CLI 退出码 0 成功 / 1 失败。
- 现代 Go（1.27）：`any`、`min`/`max`、`range n`、`slices`/`maps`、`slices.SortFunc`、`math/rand/v2`、`t.Context()`；golangci-lint v2 含 modernize linter。
- 先测试后实现。一个 commit 对应一个可独立验证的变更；不提交 broken commit。
- 不受支持的条目（无法解析的域名/CIDR/classical 行）跳过但必须用 `slog.WarnContext` 记录警告与跳过计数（typed attrs），不静默丢弃；不引入自动扩大匹配范围的优化。
- 依赖注入到 I/O 边界，核心函数保持纯函数。不将 GitHub-specific 逻辑放到 engine。
- 所有网络/CPU/文件 I/O 必须有边界与取消（HTTP 30s 超时、单源 64 MiB 上限、指数退避重试最多 3 次）；失败保持 Last Known Good：先写全新 staging 目录，全部 ruleset 成功后才替换 `--out`；`meta` 分支只在构建全部成功后由脚本推送，不 force push。
- GitHub Actions checkout/cache/setup 使用完整 commit SHA。
- **少编译 Go 的流水线原则**：`sync-rules.yml` 用 `actions/cache` 按 `cmd/**/*.go`、`internal/**/*.go`、`go.mod`、`go.sum` 的内容哈希精确缓存静态二进制（`CGO_ENABLED=0`，不使用 `restore-keys` 模糊命中）；缓存命中时跳过 `actions/setup-go` 与 `go build`。修改同步流水线时保持该性质：手动 `workflow_dispatch`、定时 cron 和只改 `providers.yaml` 的推送都不应编译 Go。
- PR 测试离线，自造 fixture；公开仓库不放任何秘密、私有订阅或缓存凭据。
- 不修改未经授权的发布分支；不 force push；不擅自 commit、push 或打 tag。

## 包结构约定

- `internal/rule` 纯领域：IR、normalize、dedup、canonicalize（无损域名后缀裁剪/合并与 CIDR 归并）、sort，不 import 网络/文件系统。
- `internal/parser` 规则来源解析与类型转换：导出 `Parser` 类型与包内注册表 `map[string]Parser`（`Get` 取用，必须显式指定 parser 名，无默认）、`Convert(behavior, items)`（坏行跳过并返回 skipped 计数）；`classical.go` 保留 classical 行解析。
- `internal/compiler` 导出 `CompileYAML`/`CompileText`/`CompileMrs`（`.mrs` 仅支持 `domain`/`ipcidr`，纯 Go writer 依赖 `klauspost/compress/zstd`），输出确定性且对无法表达的 kind 报错。
- `internal/source` 仅提供 `HTTPFetcher`（标准 `http.Client`，默认环境代理与重定向；指数退避 + jitter + `Retry-After`，重试 408/429/5xx 与瞬时网络错误）。
- `internal/engine` 编排 fetch（`errgroup` 并发上限 8）→ parse → dedup → domain `exclude` → canonicalize → sort → 非空断言 → compile → staging → 原子替换；只抓取被 ruleset 引用的源。
- `cmd/clash-rule-cn` 只提供 `version` 与 `sync`（`--config` 默认 `providers.yaml`，`--out` 默认 `dist`）。
- `scripts/publish-git.sh` 只做纯 git 发布：首次建 orphan 根提交，后续非 force 快进，无变更不提交。

## 完成每个任务前

1. 更新相关 README/配置/fixture。
2. 运行 `go fmt ./...`、`go vet ./...`、`go test ./...`、`go test -race ./...`、`golangci-lint run`；相关 fuzz seed、golden 测试保持通过。
3. 若修改 pipeline 或 CLI，执行本地离线 `sync` 冒烟与 `bash -n scripts/publish-git.sh`；必要时验证真实上游（失败时如实记录未验证项）。
4. 汇报已实现功能、实际命令和结果、未覆盖项、下一步。未执行不得写通过。
