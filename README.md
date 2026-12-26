# clash-rule-cn

面向中国网络场景的 Clash/Mihomo Rule Provider 聚合、转换及分发工具。
单文件声明配置与自定义规则，输出确定性 provider 产物，失败时保留上一版可用的 `meta` 分支。

## 规则集合

| 规则集 | behavior | 说明 |
|---|---|---|
| `private-domain` | domain | 私有/本地域名 |
| `lan-ip` | ipcidr | LAN CIDR（RFC 1918 + ULA + MetaCubeX private） |
| `feiniu` | domain | 飞牛私有域名（维护者自有数据） |
| `cn-direct` | domain | 中国网络常用直连域名（Loyalsoldier direct + MetaCubeX geolocation-cn + 自维护） |
| `cn-ip` | ipcidr | 中国 IP 段（Loyalsoldier cncidr） |
| `non-cn` | domain | 非中国常用域名（MetaCubeX geolocation-!cn） |
| `bilibili` / `douyin` / `tencent` | domain | 国内常用应用 |
| `ai-openai` / `ai-anthropic` / `ai-gemini` / `ai-cursor` | domain | AI 服务 |
| `google` / `microsoft` / `apple` / `youtube` / `netflix` / `disney` / `tiktok` / `telegram` / `steam` | domain | 常用平台 / 流媒体 / 游戏 |
| `telegram-ip` | ipcidr | Telegram IP 段（Loyalsoldier telegramcidr） |
| `proxy` | domain | 全局代理域名（Loyalsoldier proxy；裸域名保持精确匹配） |
| `gfw` | domain | GFW 域名（Loyalsoldier gfw） |
| `reject` | domain | 广告/拦截域名（Loyalsoldier reject；消费端策略配 `REJECT`） |

每个集合是同策略匹配集合，不含 DIRECT/PROXY；路由策略由消费端选择。
产物提供 Clash YAML（`payload:`）、text `.list` 与 Mihomo `.mrs` 二进制（仅 `domain`/`ipcidr`）三种格式。

## 配置与自定义规则

所有源与自定义规则统一定义在根目录 `providers.yaml`：

```yaml
sources:
  loyal-direct:                              # 远程源：url + 必填 parser
    url: https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/direct.txt
    parser: yaml
  local-private:                             # 内联自定义规则：entries
    entries: ['localhost', '+.lan', '+.local', '+.internal']
  custom-cidr:                               # 纯文本 CIDR 列表
    url: https://example.com/list.txt
    parser: cidr

rulesets:
  private-domain:
    behavior: domain                         # domain | ipcidr | classical
    sources: [local-private]
    exclude: [mtalk.google.com]              # 可选，仅 domain：按域名后缀（含自身）剔除
    outputs: [yaml, text, mrs]               # 可选；domain/ipcidr 默认 [yaml, text, mrs]，classical 默认 [yaml]
```

**内置解析器**（`url` 源必须显式指定 `parser`，`entries` 源直接内联规则无需 parser；未指定或未知名字启动即报错）：

| parser | 行为 |
|---|---|
| `yaml` | 解析 Clash `payload:` YAML 序列 |
| `text` | 逐行解析，忽略空行与 `#` 注释行，保留每行原始规则字符串 |
| `cidr` | 逐行提取合法 CIDR（`netip.ParsePrefix`） |

`entries` 直接作为内联规则字符串列表，与远程源走同一套规则解析管线。按 ruleset 的 `behavior` 解析：

- `behavior: domain`：裸域名 `example.com` 仅精确匹配自身；`+.example.com` 匹配自身及所有层级子域；`.example.com` 仅匹配子域（不含自身）。构建时做无损规范化：同名的裸域名与 `.example.com` 合并为 `+.example.com`；已存在的 `+.example.com` 会吸收同值及其所有子域条目，`.` 条目会吸收其真子域条目，不改变任何匹配结果。
- `behavior: ipcidr`：裸 CIDR（如 `10.0.0.0/8`）。构建时做无损归并：被超网包含的前缀吸收、同长且对齐的兄弟前缀合并为父前缀（不扩大地址范围）。
- `behavior: classical`：每行 `KIND,value[,no-resolve]`，支持以下 KIND：
  - `DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-KEYWORD`、`PROCESS-NAME`
  - `IP-CIDR`、`IP-CIDR6`（可带 `no-resolve`）

  classical 保持输入顺序，不做排序、后缀裁剪或 mrs 输出（`outputs` 指定 `mrs` 启动即报错）；`parser: yaml` 适用于 `payload:` 内已是 classical 行的源（例如 `DOMAIN-SUFFIX,example.com`），`parser: text` 适用于每行一条 `KIND,value` 的纯文本源。

无法解析的条目会被跳过并记录 `skipped invalid rules` 警告（含 ruleset、source 与跳过条数），不会中断构建。
每个 ruleset 结果为空时构建失败；任一被引用的远程源抓取失败（3 次指数退避重试耗尽）时整体失败。

## 本地运行

```bash
go run ./cmd/clash-rule-cn sync                          # 读取 providers.yaml，输出到 ./dist
go run ./cmd/clash-rule-cn sync --config providers.yaml --out .work/out
go run ./cmd/clash-rule-cn version
```

`sync` 先写入同级临时目录，全部产物（`<out>/rules/<ruleset-id>.yaml|.list|.mrs` 与 `<out>/README.md`）写成功后才替换 `--out` 目录（Last Known Good）。

## 消费端用法

```yaml
rule-providers:
  cn-direct:
    type: http
    behavior: domain
    format: yaml
    url: https://raw.githubusercontent.com/rockcookies/clash-rules-cn/meta/rules/cn-direct.yaml
    path: ./rules/cn-direct.yaml
    interval: 86400
  cn-ip:
    type: http
    behavior: ipcidr
    format: yaml
    url: https://raw.githubusercontent.com/rockcookies/clash-rules-cn/meta/rules/cn-ip.yaml
    path: ./rules/cn-ip.yaml
    interval: 86400

rules:
  - RULE-SET,private-domain,DIRECT
  - RULE-SET,cn-direct,DIRECT
  - RULE-SET,cn-ip,DIRECT,no-resolve
  - MATCH,DIRECT
```

`no-resolve` 影响 cn-ip 是否触发 DNS 解析，按需求调整。`format: text` 消费 `.list` 文件；`format: mrs` 消费 `.mrs` 文件（仅 `domain`/`ipcidr`，Mihomo 直接加载位图，免 YAML 解析），例如：

```yaml
rule-providers:
  cn-direct:
    type: http
    behavior: domain
    format: mrs
    url: https://raw.githubusercontent.com/rockcookies/clash-rules-cn/meta/rules/cn-direct.mrs
    path: ./rules/cn-direct.mrs
    interval: 86400
```

## 流水线与发布

无需配置 GitHub environment、仓库变量或密钥。`Sync rules` 支持三种触发方式：

1. **手动触发**：Actions 页面运行 `Sync rules`（`workflow_dispatch`）。
2. **定时生成**：每天 4 次 cron（`17 2,8,14,20 * * *` UTC）。
3. **推送触发**：`main` 分支上 `providers.yaml`、`cmd/**`、`internal/**`、`go.mod`/`go.sum`、`scripts/publish-git.sh` 或 workflow 变更。

**尽量少编译 Go**：`sync-rules.yml` 用 `actions/cache` 缓存编译好的 Linux 静态二进制（`CGO_ENABLED=0`），缓存 key 为 `cmd/**/*.go`、`internal/**/*.go`、`go.mod`、`go.sum` 的内容哈希（精确匹配，无 `restore-keys` 模糊回退）。缓存命中时跳过 `actions/setup-go` 与 `go build`，直接运行缓存的二进制生成规则；只有 Go 源码或依赖定义变化时才编译一次并写回缓存。缓存被 GitHub 清理时最坏只会自动重编一次。

**发布**：生成结果通过 `scripts/publish-git.sh` 推送到 `meta` 分支的 `rules/<ruleset-id>.yaml|.list|.mrs` 与 `README.md`。首次运行自动创建 orphan 根提交（不携带 `main` 源码历史），之后非 force 快进；内容无变化时不产生新提交。构建或抓取失败不会推送，`meta` 分支保留上一版。

**CI**：`ci.yml` 在 PR、手动触发，以及 `main` 上 Go 代码/脚本/配置/工作流变更时运行测试与 lint；仅修改 `providers.yaml` 不触发 Go 测试编译，直接由 `Sync rules` 生成并验证规则。`release-cli.yml` 仅在推送 `cli-v*` tag 时编译并发布 CLI 二进制，与规则同步无关。

## 开发

```bash
mise run build   # 或 go build -trimpath -o .work/clash-rule-cn ./cmd/clash-rule-cn
mise run test    # go test ./... && go test -race ./...
mise run fmt     # go fmt ./...
mise run check   # go vet ./... && golangci-lint run
golangci-lint config verify
```

Windows 下构建产物为 `.work/clash-rule-cn.exe`，后续命令请使用对应后缀。
`golangci-lint` 版本由 `mise.toml` 固定为 2.16.0，与 CI 一致。

离线冒烟（内联 `entries`，不访问网络）：

```bash
mkdir -p .work
go build -trimpath -o .work/clash-rule-cn.exe ./cmd/clash-rule-cn
cat > .work/smoke.yaml <<'YAML'
sources:
  inline:
    entries: ['+.example.com']
rulesets:
  smoke:
    behavior: domain
    sources: [inline]
    outputs: [yaml, text, mrs]
YAML
.work/clash-rule-cn.exe sync --config .work/smoke.yaml --out .work/smoke-out
# 产物位于 .work/smoke-out/rules/smoke.{yaml,list,mrs}
```
