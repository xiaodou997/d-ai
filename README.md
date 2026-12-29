# 蓝喵 · LanMiao

[![License: AGPL v3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](LICENSE)

个人日常使用的综合 AI 工作台，支持助手、对话、生图、项目与资料管理，并提供平台和租户管理能力。

项目沿用 D-AI 的工程名称、Go module 和环境变量；单后端、单 Portal、单二进制部署。Portal 按 `userType` 动态展示菜单和主题。

## 项目状态

当前源码基线为 **v0.4.7**。平台和租户管理员可检查用户能否使用对话和生图、试算改价影响、查询请求交付与扣费，并分别核对使用费退回和充值退款。详见[版本记录](CHANGELOG.md)和[运营手册](docs/OPERATIONS_GUIDE.md)。

**升级前请核对数据库版本。** 当前源码要求 schema 57，应用不会自动迁移。若目标库仍为 schema 54，请先备份，再按[数据库发布手册](docs/SCHEMA_RELEASE_RUNBOOK.md)依次执行 [0055、0056、0057](docs/SCHEMA_CHAIN.md)。生产版本和健康状态以目标环境实际检查结果为准。

本仓库于 2026-08-05 从 UniHub 的未跟踪 `v3/` 工作目录中独立出来，UniHub 基线提交为 `cc5bc36bc93a77c0eb7aa8bd4f654e6ad5d08ad4`。当前已知状态：

- Go 后端可在 `19641` 启动，PostgreSQL/Redis 和完整 schema 初始化可复现。
- 当前源码使用 `internal/db/init.sql` 的 schema v57 完整基线。已有数据库按 `internal/db/changes/` 的迁移链显式升级，应用只校验版本。v48–v54 增加助手、私人工作区、生成图片保留策略、项目分享及内容调试授权，v55 增加演示文稿存储，v56 增加结算准入查询索引，v57 增加退回对账查询索引。
- Portal 使用蓝喵默认品牌，保留租户自定义品牌；用户与租户为蓝色主题，管理端为紫色，深色外观跟随设备设置。工作台与三端助手管理、资料成果、项目和数据访问页已接入。
- API facade、领域类型、设计系统和运行时基础设施均位于 `apps/portal/src`。
- 后端按身份、计费和 AI 等业务域组织代码，对外只部署一个服务。
- OpenAPI 已由统一后端导出到 `contracts/openapi.yaml`，Portal 类型生成链已接通。

各端验收路径和后续计划见[项目状态](docs/PROJECT_STATUS.md)。

## 目录结构

```
./
├── go.mod                      # module xiaodou/dai
├── package.json                # 单一 Portal 前端依赖与脚本
├── Makefile
├── cmd/
│   ├── openapi/main.go         # 导出统一 OpenAPI 契约
│   └── server/main.go          # 唯一二进制入口
├── internal/
│   ├── config/                 # 统一配置
│   ├── auth/                   # JWT / 黑名单 / 会话
│   ├── billing/                # 有符号 USD 余额账本
│   │   ├── ledger/             #   余额唯一读写入口（负数即欠费）
│   │   ├── pg/                 #   结算准入与已结算用量查询
│   │   └── service/            #   计费服务
│   ├── user/                   # 用户管理
│   ├── tenant/                 # 租户管理
│   ├── invite/                 # 邀请码
│   ├── payment/                # 微信支付
│   ├── announcement/           # 公告
│   ├── clientsecret/           # 敏感配置加密
│   ├── system/                 # 统计分析
│   ├── legal/                  # 法律文件
│   ├── scheduler/              # 定时任务
│   ├── ai/                     # AI 网关核心
│   └── transport/              # 统一 HTTP 层
├── internal/db/
│   ├── init.sql                # 合并后的唯一完整 schema
│   └── changes/                # 首次发布后的人工升级 SQL 与规范
├── libs/                       # 后端公共库
├── apps/
│   └── portal/                 # 单一前端应用与全部前端模块
│       ├── scripts/             # OpenAPI 类型生成与 freshness 检查
│       └── src/
│           ├── api/              # 统一请求层、facade、领域类型、生成类型
│           ├── platform/         # shell、鉴权、路由、公共业务能力
│           ├── shared/ui/        # DsUI 设计系统
│           ├── features/         # 可复用领域工作区
│           └── views/            # userType 路由页面
└── contracts/
    └── openapi.yaml             # 当前后端导出的单一契约快照
```

## 本地开发

需要 Go、Bun、Node.js 和 Docker Compose。Go 工具链版本记录在 `go.mod`，Bun 版本记录在 `package.json` 的 `packageManager`，Node.js 版本记录在 `.node-version`。D-AI 后端监听 `http://localhost:19641`。本地 PostgreSQL 和 Redis 分别使用 `15432` 和 `16379` 端口。

```bash
# 首次准备
go mod download
bun install --frozen-lockfile

# 自动创建 config.yaml；空数据卷会初始化 PostgreSQL，再启动后端
make dev

# 另开终端启动前端开发服务器
make dev-frontend

# 停止本地依赖
make deps-down

# schema 调整后重建本地数据库（会清空 D-AI 本地数据）
make db-recreate
```

当前源码要求 schema v57。需要保留数据的环境应先备份，再按[版本清单](docs/SCHEMA_CHAIN.md)逐级升级。只有确认本地数据可以清空时才使用 `make db-recreate`。

后端默认以 `dai all` 启动。生产可按拓扑运行 `dai control-api`、`dai gateway` 和 `dai worker`，角色边界与探针见 [`docs/RUNTIME_ROLES.md`](docs/RUNTIME_ROLES.md)。业务监听可用 `curl http://localhost:19641/health` 检查存活；`/ready` 和 `/metrics` 位于仅绑定回环的管理监听 `http://localhost:19642`。Portal 开发服务器使用同一后端的 Vite 代理。
本地开发管理员和数据库维护规则见 [`docs/DATABASE.md`](docs/DATABASE.md)。

## 测试

```bash
# 拉起 PostgreSQL/Redis 并跑全量（含计费集成测试）
make test

# 直接运行 go test ./...，不会启动数据库。部分集成测试依然需要外部依赖
make test-unit

make test-frontend
make typecheck
make validate-frontend-quality

# 单独验证分组路由目标原子替换与版本冲突
make test-group-route-policy

# 构建后生成 SPDX SBOM、provenance 和 SHA256 清单
make release-metadata

# 已部署环境验收（需提供公开和管理地址）
make release-smoke DAI_RELEASE_SMOKE_PUBLIC_URL=https://portal.example.com DAI_RELEASE_SMOKE_MANAGEMENT_URL=https://management.example.internal
```

`make test` 使用 `DAI_TEST_DATABASE_STRICT=1`，数据库不可用时会直接失败。
若已启动独立测试服务，可设置 `DAI_TEST_DATABASE_URL`、`DAI_TEST_REDIS_ADDR` 和
`DAI_TEST_DATABASE_STRICT=1` 后运行 `go test -count=1 ./...`。并发结算负载用例需另设 `DAI_RUN_LEDGER_LOAD=1`。

## 构建

```bash
# 独立打包蓝喵生图技能，生成 release/lanmiao-image-V2.zip
make image-skill

# 生成 release/dai，并附带数据库 SQL、许可证和第三方通知
make build

# 仅后端（当前可用于验证 Go 编译）
make build-server

# 生成生产 Docker 使用的 Linux amd64 二进制
make build-linux-amd64
```

## 文档

- [蓝喵生图技能安装与配置](docs/IMAGE_SKILL.md)适用于支持技能和 Python 脚本的 Agent，使用平台 API 密钥生成或编辑图片。
- [`docs/LANMIAO_PHASE1_DESIGN.md`](docs/LANMIAO_PHASE1_DESIGN.md)：蓝喵第一期页面、助手生命周期、数据权限与接口设计。
- [`docs/implementation/lanmiao-phase1.md`](docs/implementation/lanmiao-phase1.md)：蓝喵第一期实施顺序、任务拆分和验收清单。
- [`docs/PROJECT_STATUS.md`](docs/PROJECT_STATUS.md)：项目现状、已完成重构、剩余验收项和实施顺序。
- [`docs/DATABASE.md`](docs/DATABASE.md)：完整 schema、人工变更和版本校验规则。
- [`docs/OBSERVABILITY_RUNBOOK.md`](docs/OBSERVABILITY_RUNBOOK.md)：指标、追踪、SLO 告警和故障排查。
- [`apps/portal/README.md`](apps/portal/README.md)：Portal 目录、API facade 和契约生成说明。
- [`CONTRIBUTING.md`](CONTRIBUTING.md)：贡献流程与贡献许可要求。
- [`THIRD-PARTY-LICENSES.md`](THIRD-PARTY-LICENSES.md)：直接依赖许可证清单与发布审计范围。

## 许可证与商业授权

D-AI 采用双许可模式：

- 开源使用遵循 [GNU Affero General Public License v3.0 only](LICENSE)。AGPL
  允许商业使用，但修改后通过网络向用户提供服务时，必须履行对应源代码等
  义务。
- 不希望受 AGPL 开源义务约束的组织，可以向项目版权持有人申请单独的
  [商业许可证](COMMERCIAL_LICENSE.md)。商业许可证的具体权利仅由双方签署的
  书面协议授予。

D-AI 名称和 Logo 不随代码许可证自动授权，允许的描述性使用和修改版命名规则
见 [商标政策](TRADEMARKS.md)。外部贡献必须接受 [D-AI CLA](CLA.md)，以维持
开源与商业双许可能力。

## 第三方服务声明

D-AI 是独立开源项目，与 OpenAI、Anthropic、Google 及代码中提及的其他第三方
服务提供商不存在隶属、合作、赞助或官方背书关系。相关产品名称和商标归各自
权利人所有。D-AI 仅提供可由用户自行配置的连接能力，用户负责管理自己的凭据
并决定如何使用相关第三方服务。

## 架构原则

- **单进程单二进制**：身份、计费和 AI 领域统一运行，计费进程内调用
- **单数据库**：全 public schema，单事务覆盖计费全链路
- **人工 schema 维护**：新库执行完整 `init.sql`；首次发布后按版本人工执行升级 SQL；应用启动只校验 schema version
- **HTTP 层**：薄 chi + Huma（code-first），成功 = 强类型 2xx body，错误 = RFC 7807 `application/problem+json`
- **前端 embed**：`go:embed` 静态文件，真正单文件部署
