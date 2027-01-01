# Changelog

All notable changes to D-AI are documented in this file.

## [Unreleased]

- 修复 Gemini 中间图和预览重复计量，按候选保留独立图片；文件引用不直接计费。Claude 与 Gemini 互转保留工具失败标记。
- 兼容 Messages 模型尾部 `[1m]`，区分模型不可用（404）、线路故障（503）与真实限流（429），保留安全的参数错误码。详见 [Sub2API 0.2.34 对照与回归](docs/SUB2API_0.2.34_REVIEW.md)。

- 新增可独立安装的[蓝喵生图技能](docs/IMAGE_SKILL.md)。运行 `make image-skill` 生成安装包，支持 Agent 使用平台 API 密钥生成和编辑图片。

## [0.4.7] - 2026-12-28

- 平台终端用户列表和租户用户详情新增「开通检查」。按所选分组和模型分别核对工作台对话、生图的授权、余额、套餐、价格及线路状态。只读取现有数据，不发起生成或激活套餐。本项沿用 schema 57。

- 使用记录新增「退回对账」，默认按退回时间核对用户、租户余额与订阅、密钥额度。平台可切换原请求时间。充值订单新增「充值退款对账」，按实际退款时间核对微信和线下退款，分别显示付款和登记时间。
- 数据库基线升到 57。上线前备份，在维护窗口依次执行缺少的升级脚本。[0057](internal/db/changes/0057_20261228_settlement_refund_time.sql) 为使用费退回增加查询索引，应用不会自动执行。

- 修复 Chat 和 Messages 仅收到开场信息就断线时无法切换的问题。上游在流中明确报告额度耗尽时按限额处理，已输出内容不重复生成。
- 保留跨协议拒答说明。客服查单区分模型服务受限和内容过滤，按实际结算显示扣费。修复部分工具参数精度、Gemini 分帧用量、图片输入能力和持续推理标记。详见 [Sub2API 0.2.33 对照记录](docs/SUB2API_0.2.33_REVIEW.md)。
- 平台与租户首页可直接查 AI 使用费，按编号或时间核对交付与扣款，复制给客户的说明。计费暂停时可在运维监控复制内部交接说明。授权诊断改为主动展开后读取。
- AI 使用费退回、登记充值退款、手动撤回分别说明账户影响。提交前重新核对，异常时先查原记录。充值退款仅登记已完成的外部退款。
- 租户用户详情按用户编号查询账号和充值。提示未激活、欠费、未开放分组与读取失败。编辑备注不会重设个人使用上限。修改个人分组设置前可预览权限和倍率变化。
- 客户查单、充值订单、租户用户列表和分组设置在小屏幕展示关键信息与操作。新增[客服操作手册](docs/OPERATIONS_GUIDE.md)和[后续运营计划](docs/OPERATIONS_PLAN.md)。
- 平台与租户价格条目绑定打开时的价格表、模型和能力。新增只读改价试算，可比较 Token 阶梯、缓存、图片及视频的一倍目录价，显示表级绑定数量。修复低于一美分的单价显示。
- 仪表盘和运维监控持续显示结算准入状态、待扣金额和阻塞请求。管理端使用记录新增待复核、未发往上游、已扣款且交付中断、退回对账四种筛选。
- 经营分析区分原始扣款、退款和净扣款。个人近七天按本地自然日统计，租户概览按完整时间范围聚合。可以从概览进入同一范围的使用记录。
- 工作台默认进入独立的新对话，支持携带草稿去助手或生图。项目续聊保留归属，支持恢复进行中的助手任务、等待成果就绪及单独重试关联。
- 本人文本成果可以显式导入本机内容页，保留初始版本，支持从项目继续编辑。草稿仅保存在当前账号使用的浏览器。
- 租户用户搜索忽略过期响应。充值配置与订单加载失败时可分别重试，创建订单期间阻止重复点击。
- 数据库集成测试统一使用隔离 schema，新增用量概览基准测试。

## [0.4.6] - 2026-12-22

- Claude Opus/Sonnet 5.6 增加常用模型价格与固定账户候选；跨协议推理采用 adaptive thinking，原生请求仅移除显式 null 采样参数。非空采样参数仍由上游验证。
- Codex OAuth 清理显式占位工具及已知位置的缓存标记；仅在没有上游内置工具时清理不适用的 max_tool_calls，不取消真实上游工具调用限制或改写其他协议。
- Portal 以会话代次隔离异步状态与 401 重试，避免旧用户信息、旧 Token 和过时响应覆盖新会话。
- parse5 间接依赖更新至 8.1.1（GHSA-wp8c-jm64-5g84）。
- 演示文稿编辑器的间接依赖 Axios 从 1.20.0 更新至 1.21.0（GHSA-6746-99mh-37fc）。
- 增加 MiniMax M4/M4 Highspeed 官方默认端点参考价格、Kimi K3.1 Pro Highspeed 与 GLM-5.3-FlashX 常用同步候选，沿 LiteLLM 原模型来源选择。不会自动修改已有价卡、凭据或路由。
- 价卡支持可选 1 小时缓存写入价；只有上游 Messages 响应报告与总量一致的对应 Token 时，才以独立单价结算。未配置或未回报拆分时沿默认写入价；Kimi Chat/Responses 仅声明总量，不能从请求 TTL 推断。现有 Ultra Fast 独立费率不变，Claude Fast 不混用。
- 不增加数据库迁移，仍要求 schema 56；仍为 schema 54 的环境须先按原 0055、0056 流程备份迁移。上述变化不代表生产部署完成。
- Responses 续聊沿用生成上一轮响应的上游路由和凭据。旧版本创建或已失效的续聊引用需重发完整上下文。
- 兼容上游将同步 JSON 响应误标为 SSE 的情况，保留实际用量。仅有推理、没有答案或工具调用的响应按失败处理。
- Portal 的 DOMPurify 升级至 `3.5.1`。
- 更新 Go 网络、加密与 OpenTelemetry 依赖，以及 Portal 的 Vue、Vite 和测试工具安全版本。
- 升级 Go 最低补丁版本至 `1.26.12`，并将 `golang.org/x/net` 升至 `0.64.0`。
- 演示文稿的间接依赖 `image-size` 升级至 `2.3.0`。
- CI 与发布构建对齐 Go `1.27.5`、Bun `1.4.5` 和 Node.js `24.23.0`。

## [0.4.5] - 2026-12-02

- 生图和请求详情区分个人余额不足、欠费和租户余额不足。管理端请求记录支持按错误码、失败阶段、上游调用状态和账号筛选。
- 上游账号分别显示配置状态、手动探测和最近实际调用。账号详情可跳转到该账号的请求记录。
- 账号池模型导入标注来源。未确认模型保存为停用绑定，接入分组时校验可用凭据、模型观测及价卡。
- GitHub 重新构建本版本时，后端以源码中的 schema 56 为准。若目标库仍是 schema 54，先备份并按顺序执行 0055、0056，再切换应用；发布流程不会自动迁移数据库。
- 当前构建使用 Go 1.27.5 与 x/net 0.64.0；映射到 GPT-6.3 Astra 的 Chat/Claude 请求转 Responses 时保留明确请求的 `max`。

## [0.4.4] - 2026-12-02

- Codex 账号池更新到客户端协议版本 `0.172.0`。模型清单按 API Key 返回可用模型、上下文窗口、图片输入和推理强度。
- 原生 Responses 路由支持 Codex V2 自动压缩和独立的 `/v1/responses/compact` 接口。
- Ultra Fast 按账号资格和独立价卡开放。使用详情展示请求档位、上游回执和结算档位，明确降档时使用普通价卡。
- 数据库保持 schema 54，无需迁移。

## [0.4.3] - 2026-11-26

### Fixed
- 上游账号连接表单集中展示 API 格式、地址和密钥。新增时折叠选填项，创建后直接进入模型绑定。
- 模型发现失败时在导入弹窗内显示错误，并提供重试。
- 批量删除模型绑定的确认框恢复限宽居中，窄屏下保留操作按钮。

### Upgrade notes
- 本次为 Portal 补丁，数据库保持 schema 54。

## [0.4.2] - 2026-10-27

### Fixed
- 统一排查平台、租户和用户端页面：修复概览筛选、充值操作、通知表单、助手及资料标签在窄屏下的裁切。
- 聊天页在长输入和矮窗口下保留可阅读的消息区；移动端导航独立显示完整标签，关闭时不再接收键盘焦点。
- 共用弹窗、抽屉和日期选择面板限制在视口内，内容可滚动，底部保存、下载及确认操作可达。
- 增加页面入口清单及响应式浏览器回归命令 `bun run test:responsive`。后端沿用生产基线，数据库保持 schema 54。

## [0.4.1] - 2026-10-26

### Fixed
- 生图页在矮窗口和手机上改用页面滚动，结果和下载操作不会被输入区挤压或被期限提示条遮挡。
- 保留单条期限提示，空参考图区域收为紧凑上传按钮，输入区可收起并保留已填写的提示词和参考图。
- 下载原图使用可见文字按钮，预览弹窗提供下载入口；参考图与生成图片分别处理，未取得图片读取权限时禁用下载。
- 补充租户、用户端不同窗口尺寸下的真实浏览器下载检查。本次界面补丁使用生产 v0.4.0 基线，数据库维持 schema 54。

## [0.4.0] - 2026-10-18

### Added
- 蓝喵品牌与用户工作台，保留三端原有功能和统计概览入口，支持手机及深色外观。
- 官方、租户和个人助手的管理、授权、版本与运行；个人项目、资料成果、定向分享和回收站。
- 按指定管理员、内容范围和有效期授予诊断访问权限，支持撤回及访问审计。

### Changed
- 生成图片默认保留 24 小时，后台可配置；保存、分享和项目引用不延长图片期限，文字成果与用户上传资料另行管理。
- 私人网页图片通过当前身份和权限读取；普通对话、生图、计费、套餐和 API 密钥继续保留。
- 侧栏菜单独立滚动，版本信息固定在底部；原用户统计页以“用量概览”继续提供。

### Upgrade notes
- 数据库需按顺序执行 schema 48–54 迁移；更新程序前停止旧实例并完成备份和迁移，应用不会自动升级数据库。
- 历史生成图片也执行默认期限；历史未授权调试正文不会自动获得访问授权。

## [0.3.27] - 2026-10-17

### Changed
- 一个 API-key 上游账号固定对应一个请求端点，地址、协议、认证和 API key 在连接编辑器中一次保存；账号概览展示连接配置，列表展示 API 格式。
- 新建、更新、导入和旧端点接口统一限制为单端点，数据库 schema 47 增加账号唯一约束，防止并发写入第二个端点。
- 升级脚本先检查每个账号恰好一个端点；异常旧数据会阻止升级，不自动删除连接。提供 schema 46 回退脚本，保留账号、端点 ID 和历史关联。

## [0.3.26] - 2026-10-17

### Upstream accounts and pools

- Save API-key account credentials and endpoint connections together in one editor and transaction.
- Edit OAuth account identities and tokens together; preserve blank credentials, reject duplicate imports, and retry only failed imports.
- Fence token refresh and quota observations against concurrent account edits. Use the configured round-robin or weighted account selection.
- Discover account-specific Codex model permissions and filter unavailable models while keeping unknown or stale observations eligible.
- Query Codex, Claude OAuth, Gemini CLI and Antigravity subscription quota endpoints with bounded concurrency and shared refreshes. Failed or missing quota observations never imply exhaustion.
- Show account models, observed quota and runtime restrictions independently, with explicit model discovery and quota refresh actions.

### Protocol compatibility

- Preserve Responses timestamps and align Gemini reasoning settings with the effective upstream model.
- Use native Codex SSE and aggregate the completed snapshot for non-streaming clients, including tool calls and authoritative token usage.
- Cover all four client surfaces against four OAuth profiles for streaming tool calls and tool results, plus cancellation, retry and failure accounting.

### Upgrade notes

- No new database migration; the schema contract remains v46.
- See `docs/ACCOUNT_POOL_ACCEPTANCE.md` for manual acceptance with real upstream accounts.

## [0.3.25] - 2026-09-20

### Security and authorization

- Protect invitation bearer credentials, bind invitation use to an active tenant, and refresh the invitation authentication contract.
- Enforce disabled OAuth-pool boundaries when resolving active pool credentials.
- Encrypt sensitive upstream endpoint headers, including caller-supplied sensitive headers, before persistence.
- Sign async-task webhook deliveries with JWKS-verifiable signatures and cover the signed-delivery path with regression tests.
- Redact endpoint secrets from diagnostics and close sensitive diagnostic read paths.
- Expand multi-tenant ownership coverage for user API keys and subscription orders, and scope top-up order detail access by billing scene.

### Network security

- Harden remote image downloads against SSRF.
- Guard direct upstream HTTP egress, pin validated destination addresses, and pin proxy request targets after validation.

### Reliability

- Preserve disabled API-key and proxy states across patch/update operations.
- Preserve nullable API-key limits on patch.

### Upgrade notes

- No new database migration is introduced in v0.3.25; the schema contract remains at v46.

### Validation

- Re-run the complete Go and Portal suites, PostgreSQL no-skip gates, authorization and OpenAPI contracts, ownership regressions, release artifacts, SBOM/provenance, hardened production image, and HIGH/CRITICAL container vulnerability baseline.

## [0.3.24] - 2026-09-19

### Security and authorization

- Bind recent authentication to the current login session and require step-up authentication for MFA configuration and tenant-operations token issuance.
- Revoke pre-MFA sessions when MFA is enabled, aggregate MFA verification limits by the stable account identity, and reject reuse of the same TOTP time step across concurrent challenges.
- Make API-key runtime authorization PostgreSQL-authoritative so disable, delete, rotate, tenant suspension, and owner-account suspension take effect without relying on Redis cache invalidation timing.
- Revalidate API-key owners and JWT login sessions before every queued async-task attempt so credentials or privileges revoked while work is queued cannot continue authorizing execution.
- Treat every non-`active` account or tenant state as banned in Redis security projections and reconciliation, including locked, suspended, deleting, and purging states.
- Prevent tenant status changes from bypassing the dedicated lifecycle path that cascades account state and session revocation.
- Revoke the entire login session family when an account role or tenant scope changes so an old refresh token cannot inherit a newly elevated role or a different tenant scope.
- Keep tenant-operations tokens bound to the original operator session and current role, require recent authentication before issuance, and cap the derived token expiration at the parent access token's expiration.

### Database

- Advance the schema contract from v44 to v46.
- Add `0045_20260919_async_task_auth_reference.sql` to persist the JWT session and credential reference that authorized queued work.
- Add `0046_20260919_auth_session_context_invariant.sql` so changes to `user_type` or `tenant_id` revoke active login sessions in PostgreSQL.
- Upgrades from v0.3.23 must apply migrations 0045 and 0046 in order; do not advance `dai_schema_metadata` manually.

### Upgrade notes

- Historical queued JWT tasks that predate schema v45 intentionally have no durable authentication reference and fail closed instead of executing with an unverifiable identity.
- Role or tenant-scope changes now require affected users to sign in again because their existing refresh-token families are revoked.

### Validation

- Validate the complete Go and Portal suites, PostgreSQL no-skip gates, authorization and OpenAPI contracts, schema v46 freshness and full migration-chain replay, database ownership probes, release artifacts, SBOM/provenance, hardened production image, and HIGH/CRITICAL container vulnerability baseline.

## [0.3.23] - 2026-09-18

### Security and reliability

- Serialize JWT signing-key bootstrap and rotation across processes with a PostgreSQL transaction-level advisory lock so concurrent replicas cannot commit conflicting active signing keys.
- Enforce the signing-key database invariant with a partial unique index allowing at most one `status='active'` row, and make key reload fail closed when it sees zero or multiple active keys.
- Add deterministic concurrent two-replica rotation coverage, cross-replica signing/verification checks, and invalid active-key-count regression tests.
- This patch supersedes v0.3.22 for deployments that rely on JWT key rotation; v0.3.22 contains the unknown-`kid` refresh fix but not the active-key invariant fix.

### Database

- Advance the schema contract to v44 with `0044_20260918_jwt_active_key_invariant.sql`.
- The v44 migration refuses to proceed if the database already contains more than one active JWT signing key; inspect and repair that state before retrying the migration.

### Validation

- Keep the complete Go, Portal, PostgreSQL integration, migration-chain replay, database ownership, release-evidence, and hardened-container CI gates green after the invariant fix.

## [0.3.22] - 2026-09-18

### Security and reliability

- Refresh JWT signing keys across replicas when verification encounters a locally unknown `kid`, while serializing reloads and throttling forged-`kid` fallback database work.
- Update vulnerable Go and frontend dependency baselines and refresh the hardened production-image package baseline.
- Keep the full Go, Portal, database, schema, billing-invariant, and container security gates green in CI.

### Platform

- Remove the unused batch AI usage refund endpoint and its generated Portal/OpenAPI surface.
- Retain the single-request settlement reversal path with idempotency, original payer split restoration, and audit evidence.

### Release engineering

- Generate SBOM, provenance, and SHA-256 manifests for release builds.
- Validate standalone and embedded Portal artifacts, database release helpers, production image hardening, and HIGH/CRITICAL container vulnerabilities.
- Publish validated release bundles from successful `main` CI runs and create a GitHub Release for the package version.

### Breaking changes

- Removed `POST /api/v1/ai/usage/batch-refund` (`admin-batch-refund-usage`). Use the retained single-request settlement reversal workflow where an operator correction is required.
