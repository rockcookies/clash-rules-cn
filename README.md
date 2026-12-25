# clash-rule-cn

面向中国网络场景的 Clash/Mihomo Rule Provider 聚合、转换、验证及分发工具。
声明式配置、确定性输出、按内容哈希增量构建；上游失败时保持 Last Known Good。

> 状态：M0 开发完成，待首次人工发布（见下方[人工步骤](#人工步骤首次发布前)）。
> 实施规格见 [docs/prd/clash-rule-cn-prd.md](docs/prd/clash-rule-cn-prd.md)，架构决策见 [docs/adr/](docs/adr/)。

## 规则集合

| 规则集 | behavior | 说明 |
|---|---|---|
| `cn-direct` | domain | 中国网络常用直连域名（Loyalsoldier direct + 自维护） |
| `cn-ip` | ipcidr | 中国 IP 段（Loyalsoldier cncidr） |
| `private-domain` | domain | 私有/本地域名 |
| `lan-ip` | ipcidr | LAN CIDR（RFC 1918 + ULA） |
| `feiniu` | domain | 飞牛私有域名（维护者自有数据） |
| `ai-cursor` | domain | Cursor 相关域名（第三方来源） |

每个集合是同策略匹配集合，不含 DIRECT/PROXY；路由策略由消费端选择。
M0 产物为 YAML 与 text；MRS 于 M1 启用。

## 消费端用法

```yaml
rule-providers:
  cn-direct:
    type: http
    behavior: domain
    format: yaml
    url: https://raw.githubusercontent.com/rockcookies/clash-rule-cn/rules/rules/cn-direct.yaml
    path: ./providers/cn-direct.yaml
    interval: 86400
  cn-ip:
    type: http
    behavior: ipcidr
    format: yaml
    url: https://raw.githubusercontent.com/rockcookies/clash-rule-cn/rules/rules/cn-ip.yaml
    path: ./providers/cn-ip.yaml
    interval: 86400

rules:
  - RULE-SET,private-domain,DIRECT
  - RULE-SET,cn-direct,DIRECT
  - RULE-SET,cn-ip,DIRECT,no-resolve
  - MATCH,DIRECT
```

`no-resolve` 影响 cn-ip 是否触发 DNS 解析，按需求调整。需要跨 provider 一致
快照时用固定 commit SHA 替换 `rules` 引用。

## CLI

```bash
clash-rule-cn version
clash-rule-cn config validate --config configs/rules.yaml
clash-rule-cn plan --config configs/rules.yaml
clash-rule-cn fetch --config configs/rules.yaml
clash-rule-cn build --config configs/fixture.yaml --out .work/diag --offline
clash-rule-cn sync --config configs/rules.yaml --baseline <snapshot> --out <candidate> --report <report.json>
clash-rule-cn verify --snapshot <dir>
clash-rule-cn diff --baseline <snapshot> --snapshot <dir>
clash-rule-cn cache gc --config configs/rules.yaml
```

全局 flags：`--root`（默认 cwd）、`--cache-dir`、`--log-level`、`--timeout`。
退出码：0 成功；1 内部错误；2 配置/参数；3 fetch/parse；
4 guardrail/编译/校验；5 workspace I/O；130 中断。

## 开发

```bash
mise task run build        # 或 go build -trimpath -o .work/clash-rule-cn ./cmd/clash-rule-cn
go test ./... && go test -race ./...
golangci-lint run          # v2.16.0，含 modernize
govulncheck ./...          # v1.11.0
```

离线全链验证（CI 同款）：

```bash
.work/clash-rule-cn config validate --config configs/fixture.yaml
.work/clash-rule-cn sync --config configs/fixture.yaml --offline \
  --baseline testdata/bootstrap --bootstrap --out .work/out-a --report .work/report-a.json
.work/clash-rule-cn verify --snapshot .work/out-a
.work/clash-rule-cn sync --config configs/fixture.yaml --offline \
  --baseline .work/out-a --out .work/out-b --report .work/report-b.json
jq -e '.publish_changed == false' .work/report-b.json
diff -r .work/out-a/rules .work/out-b/rules
```
