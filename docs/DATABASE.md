# D-AI 数据库维护

## 当前基线

- `internal/db/init.sql` 是当前唯一完整结构，schema 版本为 `57`。
- 初始化脚本只允许在空 PostgreSQL schema 中执行，不能用于覆盖或修复已有数据库。
- 应用启动只校验 `dai_schema_metadata.version`，不会执行 DDL 或升级 SQL。
- `internal/db/changes/` 存放首次发布后的人工升级 SQL。
- 结构调整必须直接更新完整基线并保持 `internal/db/schema.go` 中的期望版本一致。
- 运行角色与账务表所有权契约见 [`docs/DATABASE_OWNERSHIP.md`](DATABASE_OWNERSHIP.md)；生产必须配置独立 billing pool，并在角色 provisioning 后再执行 revoke/owner 变更。

已有数据库必须从当前版本开始，按编号连续执行 `internal/db/changes/` 中的升级脚本；
不能通过直接修改版本号跳过升级。不需要保留数据的本地开发库可以使用
`make db-recreate` 按最新基线重建。

## 按退回时间查账（schema 57）

[0057](../internal/db/changes/0057_20261228_settlement_refund_time.sql) 在 `bill_settlements` 上为已退回记录建立 `(refunded_at DESC, request_id DESC)` 部分索引。原请求时间分区与历史扣费数据保持不变。现有分区构建索引时可能阻塞写入，请先备份，在维护窗口执行，确认版本 57 与索引有效后再切换应用。充值退款使用现有 `pay_refunds.refunded_at` 索引。

## 蓝喵助手数据（schema 48–50）

`ai_assistants` 保存归属、生命周期和有效版本指针；`ai_assistant_drafts` 保存可编辑内容；
`ai_assistant_versions` 保存不可变发布快照。`ai_workspace_mutations` 将操作结果与业务写入同事务保存，
用于请求重试。私人所有者通过租户、账号及用户类型复合外键约束，版本指针不能引用另一助手。
六个官方助手只在初始化或 47→48 迁移时写入，应用启动不覆盖配置。官方发布不代表租户已启用。

schema 49 增加 `ai_assistant_tenant_grants`（官方授权范围）、`ai_assistant_tenant_settings`（租户启用和接受版本）及
`ai_assistant_submissions`（不可变提交快照与最终审核结果）。授权撤回会关闭受影响租户的启用开关；重新授权仍需重新启用。
提交来源必须属于同租户的提交用户；批准结果必须是同租户拥有的助手。批准、创建和发布副本、记录幂等结果在同一事务内完成。
源助手或账号物理删除会清理提交记录，已批准的租户副本保持独立；租户删除沿用先清理账号的既有顺序。

schema 50 在既有线程上保存助手绑定、固定版本和校验后的输入；触发器阻止绑定、归属和模型被更换。
删除模板会清空外键，但保留 `assistant_bound`，避免旧接口将其当作普通对话继续执行。
`ai_workspace_assistant_runs` 关联线程、消息、异步任务、RequestID 和助手版本；每个线程同时最多一条运行记录。
任务清理后保留会话历史及 RequestID，模板删除后保留运行来源 ID；删除会话会清理运行记录。
`ai_async_tasks.owner_only` 为助手任务收紧读取、分页、取消和删除权限，旧任务默认行为保持兼容。

已有库按顺序执行 `0048_20261018_workspace_assistants.sql`、`0049_20261018_assistant_sharing.sql`、
`0050_20261018_assistant_runtime.sql`（均在 `internal/db/changes/`）；应用不会自动升级。
完成迁移后按发布流程重新应用 `ownership.sql`，将新表的 DML 权限授予 runtime role；billing role 不获得助手正文权限。

## 蓝喵受控文件与成果（schema 51）

`ai_workspace_files` 保存 tenant/user 归属、不可变内容摘要、处理状态、幂等键及后台租约；
`ai_workspace_artifacts` 通过同归属复合外键绑定一个文件快照，并保存仅所有者可见的消息/图片任务来源。
内容位于 `storage.data_dir/workspace`，不是 `file_access_links` 公共能力链接。拆分运行角色须共享持久目录。

`ai_workspace_file_garbage` 独立保存物理删除工作，不关联账号外键；用户软删除、用户/租户物理删除均不会丢失清理任务。
文件/成果软删除默认保留 30 天，失败或未完成上传满一天可清理。物理删除队列默认等待一小时，避开在途写入。
`ai_workspace_private_legacy_media` 阻止已归属网页图片使用旧 key URL 旁路读取。

`file_assets.private_web/web_task_id` 绑定网页任务临时图片，禁止签发或使用公开文件链接。
50→51 迁移仅在任务主体、资产引用、创建时间和已签发令牌哈希匹配时回填；普通外部 API 文件保持原 TTL 契约，
无法证明归属的文件不导入私人库，历史临时图片不会自动转为长期成果。
升级脚本为 `0051_20261018_workspace_assets.sql`，之后按发布流程重新应用 ownership 契约。
实现与验收范围见 [LM-05](implementation/lanmiao-phase1.md#lm-05-受控文件与成果)。

## 生成图片保留策略（schema 52）

`sys_settings.generated_image_retention` 保存平台配置，默认 24 小时，范围 1–720 小时，后台位于“系统模块”。
新网页/API 生图任务固化到期时间；任务生成的临时文件和已保存成果继承同一期限。
`ai_workspace_files.expires_at` 仅用于生成图片，触发器禁止续期；文字和用户上传文件为 NULL。
到期访问即时拒绝，原图和缩略图经有租约的队列物理回收，已保存成果不享有额外三十天保留。

51→52 升级会把历史生图任务、本站生成文件及图片成果的期限限制为不超过创建后 24 小时，保留更早的期限。
**升级前须通知用户下载历史图片；超过期限的图片升级后不可访问并将自动回收。**
迁移不会清理财务记录、文字成果或用户上传文件。当前保留策略改变只影响新任务；应用不自动执行升级。

## 个人项目与成果分享（schema 53）

`ai_workspace_projects` 仅属于终端用户；`ai_workspace_project_items` 通过三个排他的引用列关联本人线程、成果或资料。
复合外键保证项目和被关联资源的租户、用户一致。删除项目不删除独立资源；三十天后只清理项目记录和关联。
`ai_workspace_artifact_grants` 固定授权一个成果及其文件、同租户接收者和可选项目来源；撤回与到期均不能被更新复活。
图片分享不能超过文件期限。恢复不恢复旧分享；续期由所有者重新确认后新建授权。
`ai_workspace_content_mutations` 原子记录内容写操作结果，保留三十天；账号删除清理其操作结果。

`ai_workspace_assistant_runs.project_id` 是不可变历史来源，不授予内容权限，项目物理清理后保留 ID。
任务开始和每次模型调用前检查当前项目及会话关联；项目删除后仍允许已产生费用的运行完成结算。
文件 worker 同时回收过期项目和操作记录。图片期限优先于任何项目、回收站或分享引用；
普通成果回收时，被项目直接引用的底层资料继续保留。升级至 `0053_20261018_workspace_projects.sql` 后重新应用 ownership 契约。

## 余额模型

账户余额是 `bill_accounts.balance_micro` 这一个**有符号** BIGINT，单位 micro-USD
（$1 = 1,000,000）。它刻意没有 `CHECK`：**负数就是欠费**，不存在独立的欠费列。

```text
准入   balance_micro > 0
结算   balance_micro -= 成本      （可以变负，永不阻断）
充值   balance_micro += 金额      （负余额被同一次加法抵平）
```

这条规则的完整性来自「只有一个数」。此前余额由 `bill_credit_packages.remaining_credits`
和 `iam_tenants/iam_accounts.current_overdraft` 三个非负列共同表达，正负被拆开后没有
任何约束能表达「余额」，全仓 11 处各自拼装，其中两处还漏了过期过滤——「负余额仍能
发起请求」反复复发的根因就在这里。

配套约定：

- **只能通过 `internal/billing/ledger` 读写余额。** 任何地方再出现自行 SUM 额度包
  或读欠费列的 SQL，就是把第二个真相源引了回来。
- `internal/billing/invariants.Check` 是统一只读资金核查入口，检查账户余额与活跃批次守恒、批次状态、
  充值撤销、Outbox/用量链接、退款冲正、订阅订单和订阅额度边界。它既可在真实 PostgreSQL 测试中运行，
  也可由后续对账任务在一个事务快照中调用。
- 账本写路径统一遵循「先锁 `bill_accounts`，再锁 `bill_credit_lots`」的顺序；充值、扣费、过期、撤销和退款
  即使并发交错也不会形成反向锁等待。固定种子的随机并发属性测试会持续验证这一约定。
- Scheduler 每 15 分钟在 Repeatable Read 只读快照中运行 `billing/invariants.Check`，并用事务级 advisory lock
  保证多副本只执行一份。管理 `/metrics` 的最低告警组合为：
  `dai_billing_reconciliation_violations > 0`（发现差异）、
  `time() - dai_billing_reconciliation_last_run_timestamp_seconds > 1800`（对账停滞），以及
  `dai_scheduler_task_consecutive_failures{task="billing_reconciliation"} > 0`（任务失败）。差异只允许通过
  保留审计证据的修复流程处理，禁止直接改余额或批次绕过账本。
- 退款、充值撤销和 parked outbox requeue 都必须在资金事务内写入 `bill_repair_audits`；`repair_id` 与
  `idempotency_key` 唯一，before/after 快照不可变，重复请求只能复用原幂等结果，不能生成第二次资金变更。
- `bill_credit_lots` 记录每笔充值的来源和有效期，是**分摊明细，不是余额**。
  不变量：`SUM(未过期未撤销批次的 granted - consumed) = GREATEST(balance_micro, 0)`。
- 批次状态不落库，全部可推导：`expired_at` / `revoked_at` / `consumed >= granted`。
- 过期是 scheduler 每 5 分钟执行的一次**真实扣减**（`ledger.ExpireDueLots`），不是
  查询时的时间过滤，所以余额是一个只在被写入时才变化的确定值。
- 开户由 `bill_provision_account()` 触发器保证：新建租户或 `user_type = 4` 账号时
  自动建 `bill_accounts` 行。准入读不到账户会 fail-closed，所以这个不变量做成结构性
  约束，而不是依赖 6 处创建代码各自记得。

AI 请求封账时，在同一事务内记录请求结果与 `bill_settlements`。后台消费者对
`pending` 工作使用 `FOR UPDATE SKIP LOCKED`，在一次事务内写余额、流水和
`posted` 状态。投递更新、故障恢复和退款仍使用原始请求标识。

### 后付费与结算积压

准入读取已过账余额。在途并发上限（默认 32，显式 scope 策略优先，0 关闭默认值）
约束正在执行的请求。完成投递后并发名额释放，已封账的费用可能仍在等待过账，
所以不能仅由并发数推算账户的最大透支金额。

使用 `scripts/performance_baseline.sql` 分别检查租户和用户的未过账金额及余额可覆盖的部分。
查询按账户先归集 `pending` 与 `review`，再汇总，避免账户间余额互抵。缺失账户单列，
不猜测其余额。数据不含尚在运行的请求、API Key 额度或订阅用量，两种账户口径不可相加。
保持现有积压保护和对账流程，不用该报表代替准入或入账。

### 失败请求的计费口径

- 已经调用到上游 → 按上游返回的 token 照常计费（成本已真实发生，平台不替用户垫）。
- 完全没调用到上游（`attempts == 0`）→ 全额置零。
- 图片/视频这类「交付物」计量在失败时置零，与 token 不同。

这三条由 `internal/ai/adapters/postgres/pricebook_billing_test.go` 中的
`TestFailedRequest*` / `TestUnattemptedRequestIsFree` 锁定。

## 本地使用

```bash
# 空数据卷首次启动时，PostgreSQL 自动执行 init.sql 和本地 dev_seed.sql
make dev

# 查看当前 schema 版本
make db-version

# schema 调整后清空本地 PostgreSQL/Redis 数据卷并按最新基线重建
make db-recreate
```

`make db-recreate` 会删除 D-AI Compose 的本地数据，只允许在开发环境使用。

本地 Compose 会额外执行 `internal/db/dev_seed.sql`，初始化四类开发账号：

| userType | 用户名 | 密码 |
|---|---|---|
| 1 | `dai_admin` | `DaiAdmin123!` |
| 2 | `dai_platform_admin` | `DaiAdmin123!` |
| 3 | `dai_tenant` | `DaiAdmin123!` |
| 4 | `u_dai_user` | `DaiAdmin123!` |

这些凭据只用于本机开发。生产初始化不得执行 `dev_seed.sql`。

## 生产初始化

构建产物包含运行二进制和数据库 SQL 附件：

```text
release/
├── dai
└── sql/
    ├── init.sql
    ├── changes/
    ├── rollback/
    └── schema_release.sh
```

首次部署时，数据库管理员使用 `psql`、DBeaver、DataGrip 或其他 PostgreSQL
连接工具，在空 schema 中执行 `release/sql/init.sql`。应用随后以只具备运行期所需
权限的账号启动。需要升级已有库时，使用同一发布附件中的
`release/sql/schema_release.sh`，详见 [`docs/SCHEMA_RELEASE_RUNBOOK.md`](SCHEMA_RELEASE_RUNBOOK.md)。

## 首次发布后的结构变更

首次发布后，任何需要保留已有数据的结构变化都必须同时完成：

1. 在 `internal/db/changes/` 新增单向 SQL，命名为 `NNNN_YYYYMMDD_description.sql`。
2. `NNNN` 使用升级后的目标 schema 版本，版本必须连续且不可重复。
3. SQL 开头获取 advisory lock 并校验来源版本，在单个事务的最后更新目标版本和 `updated_at`。
4. 同步修改 `internal/db/init.sql`，使新数据库直接得到相同的最终结构。
5. 更新 `internal/db/schema.go` 中的 `ExpectedSchemaVersion`。
6. 在空数据库验证完整基线，在目标版本的数据库副本验证升级 SQL。
7. 发布时备份数据库，在维护窗口按版本顺序人工执行，再启动新应用。

例如数据库从版本 `3` 升级到版本 `7`，必须依次执行：

```text
0004_YYYYMMDD_description.sql
0005_YYYYMMDD_description.sql
0006_YYYYMMDD_description.sql
0007_YYYYMMDD_description.sql
```

应用版本与数据库版本不一致时会拒绝启动；它不会自动修复，也不能通过直接修改
`dai_schema_metadata.version` 跳过升级。

### 支付补偿退避

schema v17 为 `pay_orders` 增加 `sweep_attempts`、`sweep_next_attempt_at`、
`sweep_last_attempt_at` 和 `sweep_last_error`，schema v18 为重试健康统计增加部分索引，
schema v19 修复历史 v1→v18 链遗漏的 `ai_usage_logs.billing_status` 索引，schema v20 增加 billing/payment 跨域只读投影视图，schema v21 增加租户管理与分析只读投影视图，schema v22 增加管理员终端用户只读投影视图，schema v23 增加运营仪表盘只读投影视图，schema v24 增加不可变资金修复审计与 parked outbox 受控 requeue 函数，schema v25 增加账户统计和租户收入只读投影视图，schema v26 曾将路由策略归属分组，schema v27 增加分组配置并发版本，schema v28 增加租户删除生命周期，schema v29 将分组路由收口为单一策略并移除目标优先级/权重，schema v30 持久化数据清理批次进度，schema v31 允许公告删除审计事件。
支付 provider 或补偿入账失败会按
1 分钟起步、指数增长、最多 1 小时的退避写入下一次尝试时间；非终态的
`USERPAYING/NOTPAY` 查单结果使用 5 分钟延后但不增加失败次数。成功入账或关单会清理
这些字段。这样 scheduler 的 5 分钟任务超时和 advisory lock 只负责单轮执行租约，订单
重试节奏由数据库持久化，进程重启或副本切换不会把 provider 故障放大为每分钟请求。

升级已有数据库时按顺序执行 `internal/db/changes/0017_20260824_payment_sweep_backoff.sql`、
`internal/db/changes/0018_20260825_payment_sweep_health_index.sql`、
`internal/db/changes/0019_20260826_repair_billing_status_index.sql` 和
`internal/db/changes/0020_20260826_cross_domain_read_models.sql` 和
`internal/db/changes/0021_20260826_tenant_read_models.sql` 和
`internal/db/changes/0022_20260826_user_read_models.sql` 和
`internal/db/changes/0023_20260826_system_read_models.sql` 和
`internal/db/changes/0024_20260826_billing_repair_audits.sql` 和
`internal/db/changes/0025_20260830_account_tenant_read_models.sql`、
`internal/db/changes/0026_20260831_group_route_policy_v2.sql` 和
`internal/db/changes/0027_20260901_group_route_policy_version.sql`；不要直接修改
schema 版本号跳过脚本。

## 统一账号模型

所有可登录身份存储在 `iam_accounts`，由 `user_type` 区分超级管理员、平台管理员、
租户用户和终端用户。`iam_tenants` 是独立的租户业务实体。

- `user_id` 在所有账号类型中全局唯一。
- `username` 去除首尾空白后按小写全局唯一。
- 终端用户固定使用 `u_` 命名空间。
- 管理员和租户用户不能占用 `u_` 命名空间。

## 内容调试授权（schema 54）

`ai_workspace_diagnostic_grants` 绑定内容所有者、指定平台管理员和一个会话、任务、文件或成果，默认 30 分钟、最长 60 分钟。服务在每次内容读取、文件读取完成和请求调试采集前复核授权、账户状态及内容期限；删除内容撤销相关授权，恢复内容不会恢复授权。生成图片的授权到期时间不得晚于图片清理时间。

新采集内容压缩存入 `ai_workspace_diagnostic_payloads`，由 `ai_workspace_diagnostic_captures` 关联执行开始前已经生效的具体授权；新授权不会继承旧采集内容。工作台会话使用服务端校验的 `ai_request_keys.workspace_thread_id`，不信任客户端的会话标识。凭据、系统指令、媒体数据及媒体 URL 不进入快照；最多 1 MiB，最多保留 1 小时，无有效授权的快照由现有 workspace worker 分批清理。

`ai_workspace_content_access_events` 只记录对象授权 ID、操作者、动作、结果和时间，保留 90 天，不保存正文。创建和撤回通过 `ai_workspace_diagnostic_mutations` 保持幂等；读取成功必须先写入访问审计。旧 `ai_request_debug_payloads` 不再通过 API 开放，仍由原七天保留策略清理，迁移不会为历史正文创建授权。

从 `0054_20261018_workspace_diagnostics.sql` 升级后重新应用 ownership 契约。原按租户、Key、模型开启的调试接口返回 410；请求正文读取需要具体 `grant_id` 和近期认证。普通请求、费用、上游统计和重试详情仅返回运营元数据，异步任务的跨所有者运营视图不返回输入、输出、附加数据或原始错误。

## 演示文稿（schema 55）

`ai_workspace_presentations` 保存本人当前工程，`ai_workspace_presentation_versions` 保存最近 20 次云端版本，`ai_workspace_presentation_mutations` 记录幂等结果。每次保存按 expected revision 比较，历史回滚通过再次保存创建新版本。用户删除时一并清理；管理员和租户没有读取个人文稿的旁路。工程最多 8 MiB、30 页，仅接纳文字、基础形状和嵌入图片。
