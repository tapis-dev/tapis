# Tapis

[![CI](https://github.com/tapis-dev/tapis/actions/workflows/ci.yml/badge.svg)](https://github.com/tapis-dev/tapis/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-52ff00?labelColor=0a120c)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white&labelColor=0a120c)](go.mod)
[![Templates: 28](https://img.shields.io/badge/Templates-28%20Industries%20%26%20Regions-52ff00?labelColor=0a120c)](#面向真实行业场景不止是发票-ocr)
[![Dirty-Record Leakage: 0%](https://img.shields.io/badge/Dirty--Record%20Leakage-0%25%20(24%2F24%20Bench)-52ff00?labelColor=0a120c)](#可复现护栏基准测试make-bench)
[![MCP: 13 Tools](https://img.shields.io/badge/MCP-13%20Tools%20%2B%20Resources-0a120c)](docs/mcp.md)

[English](README.md) | **简体中文**

> 说明：英文 [README.md](README.md) 是本仓库唯一的权威源头。`docs/` 深度技术文档、CLI 帮助与 API 错误码均以英文维护。

> **开源、确定性的 AI-to-Database 同步与护栏引擎。将凌乱的 PDF、扫描件、Office 文档、邮件与聊天附件转化为经过严格数学与规则校验的数据库记录：零幻觉错误写入、多语种提示词注入防御、防篡改 SHA-256 哈希链审计日志，以及 100% 数据主权。**

*Tapis*（马来语意为「筛选 / 过滤」）**不是又一个云端 OCR 套壳**。它是一道可自托管、可完全离线部署的**确定性校验与安全边界**，横亘在任意多模态大模型（支持 28 家云端与本地模型供应商，自带密钥 BYOK）与你的生产业务数据库之间。无论你处理的是制造业 COA 质检报告、工程进度请款单、保险理赔、报关装箱单、商业租约、医疗检验单还是全球税务发票，Tapis 绝不盲信大模型的置信度分数：它会对非受信文档进行多语种间接提示词注入隔离，执行三层确定性数学/规格/CEL/Webhook 校验，利用确定性报错信息自动触发单轮自纠错修复，把真正的异常路由至键盘优先的可视化人工复核台 (Human-in-the-Loop, HITL)，将每一步决策写入防篡改 SHA-256 审计日志，并把人工修正沉淀为本地供应商规则以持续提升自动通过率 (STP)。

![Tapis 工作台可视化复核界面与字段高亮及确定性数学校验](docs/assets/workbench-preview.png)

```text
  [PDF / 扫描件 / XLSX / DOCX / PPTX / EML / HTML / 目录 / IMAP / S3 / 聊天 Webhook]
                                       |
                                       v
        +------------------------------------------------------+
        |  1. 零 CGO 通用格式桥接与非受信隔离层                   |
        |     随机 Nonce 隔离 <untrusted_document_data> +       |
        |     多语种间接提示词注入 & 隐藏 HTML / 零宽字符扫描      |
        +------------------------------------------------------+
                                       |
                                       v
        +------------------------------------------------------+
        |  2. BYOK 多模态模型抽取（支持 28 家云端与本地供应商）    |
        |     Gemini / Claude / OpenAI / DeepSeek / Qwen /     |
        |     Ollama / vLLM + 供应商记忆 Few-Shot 注入           |
        +------------------------------------------------------+
                                       |
                                       v
        +------------------------------------------------------+
        |  3. 三层确定性合规校验引擎                              |
        |     L1: sum_match, add_match, ratio_in, regex, lookup|
        |     L2: 沙箱 Google CEL (IBAN / Luhn / USCC / 规格范围)|
        |     L3: 外部合规 Webhook (VIES / ERP 实时核验)         |
        |     + 确定性报错反馈单轮自纠错循环                      |
        +------------------------------------------------------+
                         /                        \
                     [通过]                 [拦截 / 政策 / 注入隔离]
                       /                              \
                      v                                v
                 [自动批准]                   [可视化人工复核台 Studio]
                      \                   (PDF.js 框选 + 安全拦截 + 差异修正)
                       \                              /  -> 供应商记忆飞轮
                        v                            v
        +------------------------------------------------------+
        |  4. 幂等同步目标 + SHA-256 防篡改哈希链审计账本         |
        |     PostgreSQL / MySQL / SQL Server 主子表 ACID /     |
        |     HMAC 重试 Webhook / CSV / JSONL + MCP Server     |
        +------------------------------------------------------+
```

## 面向真实行业场景（不止是发票 OCR）

传统 SaaS ERP 通常只在自家云端处理通用应付发票。Tapis 100% 由声明式 YAML Schema 驱动，覆盖任何「AI 悄悄写错一行数据就不可接受」的企业级行业工作流（内置 **28 套**跨行业与多国模板）：

| 行业工作流 | 内置模板 | 写库前强制执行的确定性护栏 | 数据主权控制 |
| :--- | :--- | :--- | :--- |
| **制造 / 电子 / 石化 / 生物** | `manufacturing/coa-quality-report` | 通过 CEL 校验每条化验指标处于 `[min_spec, max_spec]`；有效期 > 生产日期；危化品及 >=5,000 kg 强制 QA 签核 | `local_only: true`（配方永不出内网） |
| **金融与保险理赔** | `insurance/claim-intake` | 出险日期位于 `[policy_start, policy_end]`；`claimed_gross - deductible == net_payable`；赔付不超保额上限 | `local_only: true`，90 天留存，PII 脱敏 |
| **建筑与数据中心工程** | `construction/progress-claim` | BOQ 累计金额核对；`累计 - 上期核定 - 质保金 == 本期净请款`；不超合同加变更总额；10% 质保金校验 | 自托管 Postgres / Webhook / JSONL |
| **国际贸易与物流清关** | `logistics/customs-packing-list` & `bill-of-lading` | 箱件数量/重量求和；逐箱校验 `毛重 >= 净重`；6-10 位 HS 编码校验；管制/危化品拦截 | 离线 Ollama/vLLM 或 BYOK |
| **商业地产与 REITs** | `realestate/commercial-lease` | `租期结束 > 开始`；`基础租金 + 物业费 == 总额`；押金 1-6 个月区间；年涨幅 `<= 15%`；自动续约拦截 | 租户/业主/担保人 PII 脱敏 |
| **医疗与临床检验** | `healthcare/lab-medical-report` | 逐项核对 `[ref_low, ref_high]` 与异常标记一致性；危急值/异常指标强制医生复核 | `local_only: true`，30 天留存，患者脱敏 |
| **人力资源与薪酬** | `hr/payroll-payslip` | `基本工资 + 津贴 + 加班 == 应发`；`应发 - 税 - 法定扣款 == 实发`；高额加班/高管薪酬审计 | `local_only: true`，90 天留存，银行卡脱敏 |
| **教育与大宗商品** | `education/transcript-admission` & `commodities/weighbridge-ticket` | 学分求和与 GPA 区间；地磅 `毛重 - 皮重 == 净重`、水分/杂质指标上限与降级拦截 | 学生信息脱敏；矿区/工厂离线可用 |
| **全球税务与财务** | 14 套区域模板（中国、马、新、欧、日、韩、阿、巴、美、沙） | 中国数电发票 GB 32100 USCC Base-31 校验、LHDN MyInvois QR、IRAS 9% GST、欧盟 Mod-97 IBAN、日本适格请求书 Mod-9、三单匹配 | 零云端锁定，纯文本上下文可迁移 |

## 横向对比

| 能力维度 | 云端 OCR SaaS (Rossum / Mindee) | 文档解析 API (LlamaParse / Reducto) | 工作流编排 (`n8n` + LLM) | **Tapis** |
| :--- | :--- | :--- | :--- | :--- |
| **确定性数学、税率与三单匹配护栏** | 模板受限、定制昂贵 | 无（仅输出文本/JSON） | 手写节点脆弱难维护 | **三层引擎（L1 YAML + L2 CEL + L3 Webhook）** |
| **键盘优先的可视化人工复核台** | 按席位收费 | 无 | 无 | **内置（BCP-47 多语种界面、原图高亮定位、一键修正）** |
| **按供应商沉淀的纠错规则** | 锁死在 SaaS 平台 | 无 | 无 | **本地 SQLite + 可 Git 管理的 JSON/Markdown 规则** |
| **模型自由与离线内网部署** | 厂商锁定 | API 锁定 | 手工对接、无评估 | **自带密钥 BYOK（28 家云端/本地供应商）+ `tapis eval`** |
| **可互操作 Agent 上下文（零登录门槛）** | 云端登录门禁 | 无上下文层 | 私有 JSON | **模型上下文协议 MCP（13 工具 + `tapis://` 资源）+ `context` 导出 + `SKILL.md`** |

## 常见疑问 (FAQ)

<details>
<summary><strong>为什么不直接写一个 Agent Skill (<code>SKILL.md</code>) 加 50 行 Python 脚本？</strong></summary>

`SKILL.md` 是运行在 Agent 上下文中的**概率性软提示**，不是不可绕过的硬边界。供应商 HTML/PDF 里的隐藏提示词注入、长上下文漂移，或本地开源小模型都可能导致 Agent 跳过约束直接把脏数据写进数据库。正确架构是将数据库写权限**留在 Agent 之外**：用你自己的 Agent/Skill 负责编排，并接入 [`tapis mcp`](docs/mcp.md)（配合 [`skills/tapis/SKILL.md`](skills/tapis/SKILL.md)）作为硬性的确定性校验、人工复核与 SHA-256 审计闸门。

</details>

<details>
<summary><strong>为什么不能只靠 LLM Structured Outputs (<code>json_schema</code>) 或 Pydantic？</strong></summary>

`json_schema` 和 Pydantic 只能保证**语法合法**（字段是数字和字符串），不能保证**业务与数学正确**。带 Structured Outputs 的大模型依然会自信地输出 `subtotal: 1000, tax: 80, total: 1090`、错误税率、篡改过一位的 IBAN 账户、伪造的税务二维码链接、重复报销单或超出 PO 15% 的账单。Tapis 在写库前强制执行跨字段数学校验、沙箱 Google CEL 校验位、三单匹配、外部 Webhook 核验、提示词注入隔离与人工签核。

</details>

<details>
<summary><strong>下一代更强的前沿模型会不会让这个工具过时？</strong></summary>

不会。即便模型准确率达到 **100.00%**，也无法替代三个非模型层面的刚需：(1) **原始单据本身就有供应商算错、重复开票、指标超标或恶意提示词注入**；(2) **企业内控与职责分离**要求大额或受监管单据必须经过主管/QA 签核并留存防篡改 SHA-256 审计日志；(3) **跨系统状态核对**（例如该发票是否与上周已付款重复、是否超过 ERP 采购订单余额）。更强的模型只会让 Tapis 更快、自动通过率 (STP) 更高，但不会消除确定性安全边界的必要性。

</details>

<details>
<summary><strong>为什么默认用 SQLite？能在真实企业生产环境跑吗？</strong></summary>

零 CGO 单二进制 SQLite WAL（带版本化 `schema_migrations` 与完整索引）仅用于存储 Tapis 自身的运行队列、供应商记忆与 SHA-256 审计账本，让团队 30 秒即可零运维启动；而**生产业务数据会直接主子表 ACID 同步至 PostgreSQL、MySQL / MariaDB、Microsoft SQL Server、带 HMAC 签名的重试 Webhook，或财务 CSV/JSONL**。底层 `store.Repository` 与 `store.BlobStore` 均采用解耦的 Go 接口，所有流水线与规则还可通过 `tapis context export` 导出为纯文本纳入 Git。

</details>

## 可复现护栏基准测试（`make bench`）

无需任何 API Key，直接运行 `make bench` 即可复现覆盖全球、亚太、欧盟与物流场景的 **24 个硬核单据测试集**（详见 [`benchmarks/README.md`](benchmarks/README.md)）：

| 评估指标 | 裸 VLM 靠置信度直写数据库 | **Tapis 确定性护栏** |
| :--- | :---: | :---: |
| **脏数据泄漏率**（算术差错、错误税率、伪造二维码、坏 IBAN、重复单、三单超付） | `13 / 13` (`100.0%` 泄漏) | **`0 / 13` (`0.0%` 泄漏)** |
| **风控签核拦截**（大额审批、IMDG 危化品货物） | `0 / 2` | **`2 / 2` (`100%` 拦截待复核)** |
| **多语种与地区格式自动修复**（多国月份/历法、货币符号、5 分舍入） | 需人工清理 | **`4 / 4` (`100%` 自动标准化)** |
| **干净单据自动通过率 STP**（零误报） | `9 / 9` | **`9 / 9` (`100%` 自动放行)** |
| **确定性护栏平均耗时** | N/A | **单文档平均约 `42 微秒 (us)` / p95 `< 0.1 ms`** |

## 30 秒快速上手（无需 API Key）

### 方式一：Docker Compose（最快，无需安装 Go/Node，内置 `poppler-utils`）

```bash
git clone https://github.com/tapis-dev/tapis.git && cd tapis
docker compose up --build
```

在浏览器打开 **http://127.0.0.1:8080**（界面会根据浏览器语言自动切换为简体中文、English 或 Bahasa Melayu），点击顶部 **「加载样例」** 或拖入任意 PDF/图片，即可完整体验抽取、确定性数学拦截、原图字段高亮、保存供应商规则以及防重写入数据库。

### 方式二：源码编译零 CGO 单二进制文件（需 Go 1.26+ 与 pnpm 10+）

```bash
make build
./bin/tapis up --pipeline examples/pipelines/supplier_invoices.yaml
```

### 方式三：从内置 28 套行业/国家模板一键初始化

```bash
# 查看全部 28 套内置模板
./bin/tapis templates

# 初始化中国数电发票或制造业 COA 质检流水线并立即启动
./bin/tapis init --template cn/vat-fapiao --out ./my_fapiao.yaml
./bin/tapis up --pipeline ./my_fapiao.yaml
```

### 方式四：接入真实多模态模型（支持 28 家供应商，模型与推理档位完全由你掌控）

可在 Studio 的 **「AI 模型与设置」** 页面实时配置（支持一键拉取厂商实时模型列表），或通过环境变量传入：

```bash
# 示例 A：DeepSeek / OpenAI / OpenRouter / 阿里云百炼 / 智谱 / 月之暗面 / 本地 Ollama / vLLM
export TAPIS_API_BASE="https://api.deepseek.com/v1"
export TAPIS_API_KEY="sk-..."
export TAPIS_MODEL="deepseek-flash"

# 示例 B：Google Gemini 原生 PDF 与视觉
# export GEMINI_API_KEY="AIza..."

# 示例 C：Anthropic Claude 原生 PDF 与视觉
# export ANTHROPIC_API_KEY="sk-ant-..."

# 可选：开启 AES-256-GCM 静态密钥加密与多用户 RBAC (admin / manager / clerk)
# export TAPIS_MASTER_KEY="replace-with-strong-32-char-master-key"
# export TAPIS_USERS="alice:admin-secret:admin,bob:mgr-secret:manager,claire:clerk-secret:clerk"

./bin/tapis up
```

完整 28 家供应商配置说明见 [`docs/providers.md`](docs/providers.md)。

## 常用 CLI 命令

```bash
tapis up [--addr :8080] [--db ./data/tapis.db] [--pipeline ./pipeline.yaml]
tapis templates [--region CN] [--industry finance] [--query invoice]
tapis providers [--category cloud|gateway|local|builtin] [--json]
tapis init --template cn/vat-fapiao [--out ./my_fapiao.yaml]
tapis validate examples/pipelines/*.yaml templates/*/*.yaml
tapis test --fixture templates/fixtures/cn-vat-fapiao.json
tapis ingest --auto --split --dir ./scans --concurrency 4
tapis eval --pipeline supplier_invoices
tapis mcp [--db ./data/tapis.db] [--read-only]
tapis context export --out ./tapis-context
tapis context import --dir ./tapis-context [--dry-run]
tapis audit verify [--db ./data/tapis.db] [--json]
```

## SDK、MCP 与完整英文参考文档

- **MCP 服务端 (`tapis mcp`)**：零依赖 stdio JSON-RPC 服务，暴露 13 个确定性工具与标准 `tapis://` 资源：[`docs/mcp.md`](docs/mcp.md)
- **可迁移上下文与 Agent Skill**：[`docs/interoperable-context.md`](docs/interoperable-context.md) 与 [`skills/tapis/SKILL.md`](skills/tapis/SKILL.md)
- **零依赖官方 SDK**：[`sdk/typescript/`](sdk/typescript/) 与 [`sdk/python/`](sdk/python/)
- **OpenAPI 3.1 规范**：[`docs/openapi.yaml`](docs/openapi.yaml)
- **技术参考文档（英文 SSOT）**：
  - [声明式 Pipeline YAML 规范](docs/pipeline-reference.md)
  - [Google CEL 规则手册](docs/cel-cookbook.md)
  - [数据源与数据库同步连接器参考](docs/connectors.md)
  - [自托管部署与安全加固指南](docs/self-hosting.md)
  - [系统架构总览](docs/architecture.md)
  - [UX 文案与多语种 i18n 规范](docs/ux-copy-guidelines.md)（`pnpm check:copy`、`pnpm check:i18n`）

## 参与贡献

欢迎提交 PR！你可以用极低门槛为全球社区做贡献（详情见 [CONTRIBUTING.md](CONTRIBUTING.md)）：
1. **贡献行业或国家模板（零 Go / React 代码改动）**：在 `templates/` 下新增 1 个 YAML 模板与 1 个 `templates/fixtures/` 测试夹具，运行 `make test-fixtures` 即可自动接入 CLI、Studio 模板库与 CI。
2. **贡献 Studio 界面新语种（仅需 1 个 BCP-47 JSON 文件）**：复制 [`web/src/locales/en.json`](web/src/locales/en.json) 为 `web/src/locales/<bcp47>.json`（例如 `ja.json`、`ko.json`、`zh-TW.json`、`th.json`、`id.json`、`es.json`、`de.json`、`fr.json`），在 `SUPPORTED_LOCALES` 注册原生语言名，运行 `cd web && pnpm check:copy && pnpm check:i18n && pnpm test && pnpm build` 通过 100% 键位与占位符一致性校验即可提交 PR。
3. **提交疑难单据挑战**：遇到难以解析或校验的真实脱敏单据，欢迎通过 [Hard Document Challenge](.github/ISSUE_TEMPLATE/hard_document.yml) 提交给我们。

## 开源协议

本项目基于 [Apache License 2.0](LICENSE) 开源。
