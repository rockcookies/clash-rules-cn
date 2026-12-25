# clash-rule-cn 开发指引

面向中国网络场景的 Clash/Mihomo Rule Provider 聚合、转换、验证及分发工具。
实施规格见 `docs/prd/clash-rule-cn-prd.md`；架构决策见 `docs/adr/`。

## Source of Truth

- 以 PRD 的 MUST 契约（§2.3 F01–F12）及已批准 ADR 为准。
- 若 PRD 示例与真实 Mihomo 行为不一致，先补 Spike/fixture 和 ADR，不能偷偷改变规则。
- 不猜测源格式、校验结果、许可证、依赖版本或 Action SHA；实际验证后记录。

## 工作纪律

- 使用中文项目文档、专业术语保留英文。
- 错误处理统一 samber/oops：每包一个 `var ob = oops.In("<pkg>")`，低基数消息，变量数据进 `.With()` 不进消息；退出码分类用 sentinel error + `errors.Is`。
- 现代 Go（1.27）：`any`、`min`/`max`、`range n`、`slices`/`maps`、`slices.SortFunc`、`math/rand/v2`、`os.Root`、`t.Context()`、`testing/synctest.Test`；golangci-lint v2 含 modernize linter。
- 先测试后实现。一个 commit 对应一个可独立验证的变更；不提交 broken commit。
- 不绕过 guardrails、不静默丢弃 unsupported rules、不引入自动扩大匹配范围的优化。
- 依赖注入到 I/O 边界，核心 processor 保持纯函数。不将 GitHub-specific 逻辑放到 engine。
- 先实现 M0 最小闭环；不提前引入数据库、复杂 DI、动态插件。
- 所有网络/CPU/内存/文件 I/O 必须有边界与取消；失败保持 Last Known Good。
- GitHub Actions checkout/cache/setup 使用完整 commit SHA；工具锁必须是实际 hash。
- PR 测试离线，自造 fixture；公开仓库不放任何秘密、私有订阅或缓存凭据。
- 不修改未经授权的发布分支；不 force push；真实上线须人工审批 source。

## 包结构约定

- `internal/rule` 纯领域：IR、normalize、dedup，不 import 网络/文件系统。
- `internal/parser` / `internal/processor` / `internal/compiler` 只依赖 `internal/rule` 与端口。
- `internal/engine` 编排，通过 `ports.go` 接口依赖 adapter；`cmd` 装配 registry。
- 每包一个主类型一个文件（`fetcher.go`、`compiler.go`）；错误定义集中在 `errors.go`。

## 完成每个任务前

1. 更新相关 ADR/README/配置 schema/fixture。
2. 运行 `go fmt ./...`、`go vet ./...`、`go test ./...`、`go test -race ./...`；相关 fuzz seed、golden 与 integration。
3. 若修改 pipeline，执行 cold/warm/repeat/no-change；若修改发布，执行 fake remote 冲突测试。
4. 汇报已实现 AC ID、实际命令和结果、未覆盖项、下一步。未执行不得写通过。
