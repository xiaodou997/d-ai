# D-AI

[![License: AGPL v3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](LICENSE)

统一 AI 服务（单后端 + 单前端 + 单二进制部署）。

D-AI 在一个进程中提供身份、权限、计费和 AI 能力，Portal 按 `userType` 动态展示菜单和主题。

## 项目状态

> 重构代码和自动化门禁已收口；真实 Provider、支付域名/证书/回调和目标环境 smoke 在上线后执行。

本仓库于 2026-08-05 从 UniHub 的未跟踪 `v3/` 工作目录中独立出来，UniHub 基线提交为 `cc5bc36bc93a77c0eb7aa8bd4f654e6ad5d08ad4`。当前已知状态：

- Go 后端可在 `19641` 启动，PostgreSQL/Redis 和完整 schema 初始化可复现。
- 数据库使用 `internal/db/init.sql` schema v31 完整基线；已有数据库按 `internal/db/changes/` 的 v1→v31 forward-only 链显式升级，应用只校验版本，不执行自动迁移。v26/v27 将路由策略归属分组并加入目标配置乐观并发版本，v31 支持公告删除审计。
- Portal 已合并为单一前端项目，API facade、领域类型、设计系统和运行时基础设施均位于 `apps/portal/src`。
- 后端按身份、计费和 AI 等业务域组织代码，对外只部署一个服务。
- OpenAPI 已由统一后端导出到 `contracts/openapi.yaml`，Portal 类型生成链已接通。

完整缺口、验收标准和待确认的产品决策见 [`docs/PROJECT_STATUS.md`](docs/PROJECT_STATUS.md)。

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
│   │   └── outbox/             #   AI 扣费的可靠结算队列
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

开发阶段使用低于当前 schema v31 的本地数据卷建议执行一次 `make db-recreate`；需要保留数据
时必须按 `internal/db/changes/` 的连续版本顺序人工升级，不能直接修改版本号。

后端默认以 `dai all` 启动。生产可按拓扑运行 `dai control-api`、`dai gateway` 和 `dai worker`，角色边界与探针见 [`docs/RUNTIME_ROLES.md`](docs/RUNTIME_ROLES.md)。业务监听可用 `curl http://localhost:19641/health` 检查存活；`/ready` 和 `/metrics` 位于仅绑定回环的管理监听 `http://localhost:19642`。Portal 开发服务器使用同一后端的 Vite 代理。
本地开发管理员和数据库维护规则见 [`docs/DATABASE.md`](docs/DATABASE.md)。

## 测试

```bash
# 拉起 PostgreSQL/Redis 并跑全量（含计费集成测试）
make test

# 只跑不依赖外部服务的测试；计费路径会 skip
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

`make test` 设置 `DAI_TEST_DATABASE_STRICT=1`：数据库配置了却连不上时直接失败，
不会退化成 skip。计费正确性只在这些测试真的跑起来时才成立，一个全靠 skip 换来的
绿色是没有意义的。

## 构建

```bash
# 生成 release/dai，并附带数据库 SQL、许可证和第三方通知
make build

# 仅后端（当前可用于验证 Go 编译）
make build-server

# 生成生产 Docker 使用的 Linux amd64 二进制
make build-linux-amd64
```

## 文档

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
