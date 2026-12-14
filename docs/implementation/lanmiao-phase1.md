# 蓝喵第一期实施与验收清单

更新日期：2026-10-18

本清单落实 [第一期功能与数据设计](../LANMIAO_PHASE1_DESIGN.md)。已完成 LM-01 权限基础、LM-02 助手存储与管理、LM-03 官方启用与租户审核，LM-04 助手运行接入、LM-05 受控文件与成果（含生成图片限时保留补充）、LM-06 项目与分享及 LM-07 调试正文与访问审计；LM-08 蓝喵品牌与三端页面已实现，LM-09 迁移兼容与发布验收待推进。默认直接在 `main` 工作，遵循仓库 `AGENTS.md`；每个任务完成后记录验证证据，再更新状态。

第一期交付助手、个人项目与成果、新工作台及相应权限。无限画布和多步流程分别进入后续两期。本期不为原型中尚未实现的功能保留可误触的正式导航入口。

## 实施顺序

| 次序 | 任务 | 依赖 | 可以验收的结果 |
| --- | --- | --- | --- |
| 1 | LM-01 权限与契约基础 | 无 | 四类身份、资源归属、错误与能力边界明确且有测试 |
| 2 | LM-02 助手存储与版本 | LM-01 | 草稿、发布版本、复制、停用及并发控制可用 |
| 3 | LM-03 官方启用与租户审核 | LM-02 | 平台授权、租户启用、用户提交和审核全链路可用 |
| 4 | LM-04 助手运行接入 | LM-02、LM-03 | 用户通过助手完成真实对话并沿用原计费 |
| 5 | LM-05 受控文件与成果 | LM-01、LM-04 | 私人文件可持久保存、认证读取、追溯来源 |
| 6 | LM-06 项目与分享 | LM-05 | 个人项目归档、选定成果分享、撤回及回收站可用 |
| 7 | LM-07 调试正文与访问审计 | LM-01、LM-05 | 管理员内容访问服从明确授权，旧入口不能绕过 |
| 8 | LM-08 品牌与三端页面 | LM-02 至 LM-07 的契约 | 新工作台和三端助手管理可完成端到端操作 |
| 9 | LM-09 迁移兼容与发布验收 | 前述任务 | 旧数据、旧接口、拆分运行角色及新功能一起通过验收 |

前端组件设计和品牌素材整理可随接口稳定逐步推进；数据权限、真实费用和文件访问的验收不能等到界面完成后才补做。

## LM-01 权限与契约基础

- [x] 定义助手、版本、项目、成果、文件、授权的类型和归属规则，操作者与所有者分开。
- [x] 在 application 层实现归属、状态和显式授权策略，作为后续列表、详情、搜索、导出和下载用例的统一判定基础。
- [x] 规划新代码的 `domain/application/ports/adapters` 位置，登记逻辑模块映射并通过依赖检查；HTTP 层不增加数据库或文件适配器依赖。
- [x] 固化三类身份共用的应用端口与 DTO，身份单独传入，写入内容不携带归属字段；新增 HTTP 路由、近期认证和生成类型随 LM-02 至 LM-07 对应持久化用例接入。
- [x] 为匿名、同租户非所有者、跨租户用户、平台管理员、超管建立拒绝用例。
- [x] 实现 403、404、409 映射、归属绑定的分页游标、幂等请求指纹和修订检查；错误不暴露私人资源名称。

验收：资源 ID、租户 ID、用户 ID 或分享 ID 被客户端替换后，不能突破服务端判定的范围；超管角色不自动通过私人正文检查。

### LM-01 实施记录（2026-10-18）

实现文件：

- [归属与角色](../../internal/ai/workspace/domain/ownership.go)、[资源与授权类型](../../internal/ai/workspace/domain/resources.go)：内容所有者与管理操作者分开，临时租户运维身份不成为私人内容主体。
- [权限策略](../../internal/ai/workspace/application/access.go)：私人资源、助手使用与模板查看、官方版本启用、成果版本和附件授权、限时排障授权。
- [请求规则](../../internal/ai/workspace/application/requests.go)、[应用契约](../../internal/ai/workspace/ports/contracts.go)：游标、修订、幂等身份与指纹；公开目录和完整模板分别返回，分享 DTO 不含来源与存储路径。
- [工作台 HTTP](../../internal/ai/transport/workspace_self.go)、[网页运行身份](../../internal/ai/console/console_runtime_auth.go)：从验证后的登录身份取得归属，拒绝客户端指定范围和管理员临时运维身份。
- [依赖检查器](../../cmd/checkdeps/main.go)：保护工作台内层及子包，防止重新引入账号管理权限或基础设施依赖。

实际通过的验证：

```sh
go test ./internal/ai/workspace/... ./internal/ai/transport ./internal/ai/console ./internal/transport ./cmd/checkdeps
make check-module-deps
make check-authz
git diff --check
```

测试覆盖同租户和跨租户访问、超管无默认私人权限、管理员临时运维身份、外来助手版本、官方启用及接受版本、分享到期与撤回、附件归属、排障接收管理员、游标范围、同键不同正文及修订冲突。鉴权检查仍为现有 340 个 operation 全部分类通过。

LM-01 交付时的接入范围是既有工作台控制面和网页运行身份入口。当时助手、项目、文件、分享及排障尚无新增持久化用例或对外路由；助手后续实现见 LM-02。对应策略不能代替历史媒体链接或调试正文的权限改造。后续仓储必须在分页前应用归属过滤，并在同一事务内保存幂等结果和业务写入；LM-01 未做数据库迁移、账务变更或新增业务的真实数据库验收。

兼容变化：管理员临时租户运维身份访问工作台内容或提交网页运行请求会返回 403；正常租户与用户保留原归属。此前已受理任务的执行资格复核留在 LM-04，历史文件交付及调试采集收口分别留在 LM-05、LM-07。下一项是 LM-02 助手存储、草稿和版本发布。

## LM-02 助手存储与版本

- [x] 为助手、草稿、版本建立 schema 48 迁移和完整基线更新。
- [x] 实现平台、租户、私人三类归属约束，以及有效版本必须属于本助手的约束。
- [x] 实现创建、编辑、配置预览、私人保存、发布、停用、恢复、归档和复制用例。
- [x] 编辑只修改草稿；发布一次性创建版本并更新有效指针；归档保留版本记录。
- [x] 配置输入限定为允许的字段类型和变量语法，禁止可执行脚本与凭据绑定。
- [x] 复制许可在服务端执行，复制副本只带已保存的模板配置。
- [x] 将六个官方助手作为可维护内容初始化，应用启动不重复初始化。

验收：编辑已发布助手时旧版本正常可用；两个窗口竞争发布只接受一个修订；副本独立更新，停用不删除历史成果。

### LM-02 实施记录（2026-10-18）

- [应用服务](../../internal/ai/workspace/application/assistants.go)拥有发布、复制、版本和幂等事务编排；[配置校验](../../internal/ai/workspace/application/assistant_definition.go)只接受命名变量替换，预览不调用模型。
- [PostgreSQL 适配器](../../internal/ai/workspace/adapters/postgres/assistants.go)使用行锁校验修订号，使用事务 advisory lock 串行化同一幂等键，将结果与业务写入原子保存。
- [schema 48 迁移](../../internal/db/changes/0048_20261018_workspace_assistants.sql)新增助手、草稿、不可变版本与操作结果表；复合外键绑定用户类型和租户、有效版本与所属助手；账号或租户物理删除会级联清理相应记录。软删除后的保留期清理仍需在后续生命周期任务接入。
- [三端管理接口](../../internal/ai/transport/workspace_assistants.go)及 composition root 已装配。每端新增 10 个接口，OpenAPI 和 Portal 类型已同步，鉴权矩阵增至 370 个 operation。管理员和租户的维护写操作要求近期认证。

接口使用 `Idempotency-Key`，更新、发布和状态变更另需 `X-Expected-Revision`。修订值从草稿或详情返回；缺少请求头会在 HTTP 校验阶段拒绝。角色和归属从登录身份取得，正文不接收 owner 或 tenant 字段。已配置跨域的部署允许这两个请求头。

管理路径分别为 `/api/v1/admin/workspace/assistants`、`/api/v1/tenants/me/workspace/assistants` 和 `/api/v1/users/me/workspace/assistants`。用户通过 `/{assistantID}/save` 保存有效版本，平台和租户通过 `/{assistantID}/publish` 发布；版本列表和管理列表使用游标分页。默认列表隐藏归档助手，`include_archived=true` 可供所有者查找和恢复；游标绑定该筛选条件。本批列表只返回本人维护范围；官方启用、租户模板发现和提交审核由 LM-03 扩展。官方助手尚不向租户或用户开放运行和复制。

验证证据：真实 PostgreSQL 下通过助手生命周期、8 路竞争发布、8 路同键重试、发布内容不可变、跨用户/租户拒绝、复制许可、分页归属、失败事务回滚、物理删除及默认内容保留测试；通过 47→48 升级和 v1→v48 完整迁移链。HTTP 测试验证身份、路径和请求头实际绑定、近期认证与非法输入拒绝。OpenAPI 语义比较确认原有 340 个接口及原有 schema 定义未改变。

完整 `make test` 已在严格数据库模式下通过。回归中同步了三个旧测试准备方式：0047 回滚测试固定使用历史 47 基线，资产切换用例按顺序应用后续迁移，公告测试改用隔离 schema。未重建或升级本机旧测试库的 public schema。最后补充归档筛选后，再次通过相关工作台、HTTP、服务装配及跨域测试。

执行命令：

```sh
make test-db-up
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 go test ./internal/ai/workspace/... -count=1
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 go test ./internal/db -count=1
go test ./internal/ai/transport ./internal/transport ./cmd/server
go test ./libs/go/server
make openapi
bun run generate:api
bun run ensure:api
bun run typecheck
make check-authz
make check-module-deps
make check-schema
make test
```

本批仅在隔离测试 schema 应用迁移，没有升级现用或生产数据库。部署前必须先执行 0048，再按发布流程重新应用 ownership 契约。新的页面和助手实际模型调用分别留在 LM-08、LM-04；下一项是 LM-03 官方启用与租户审核。

## LM-03 官方启用与租户审核

- [x] 实现官方助手的全部租户或指定租户范围。
- [x] 实现租户启用开关及接受版本，新增官方助手不自动替租户启用。
- [x] 实现新版本提示、明确升级和版本撤回；接受版本必须属于同一官方助手。
- [x] 实现用户提交固定模板快照、撤回、租户审核与退回。
- [x] 批准与创建租户副本在同一事务完成；重复批准返回同一资源。
- [x] 所有审核读取仅限定已提交内容；同租户也不能查询未提交的私人助手。

验收：租户甲关闭某官方助手不影响租户乙；平台撤回租户甲授权后，其启用开关不能恢复使用；用户提交后修改私人原版不改变审核快照。

### LM-03 实施记录（2026-10-18）

实现文件：

- [授权与启用用例](../../internal/ai/workspace/application/assistant_distribution.go)：平台替换全部/指定租户范围；租户明确接受版本；官方版本撤回；公开目录只投影有效版本的介绍与输入字段。
- [提交与审核用例](../../internal/ai/workspace/application/assistant_submissions.go)：用户草稿快照、撤回、租户审核、独立副本的创建和发布，以及按当前权限检查请求重放。
- [共享契约](../../internal/ai/workspace/ports/assistant_sharing.go)、[PostgreSQL 适配器](../../internal/ai/workspace/adapters/postgres/assistant_sharing.go)和 [HTTP 接口](../../internal/ai/transport/workspace_assistant_sharing.go)：身份来自已验证会话，SQL 先按归属/授权筛选再分页。
- [schema 49 迁移](../../internal/db/changes/0049_20261018_assistant_sharing.sql)：新增授权、租户启用和提交快照三张表；复合外键限制来源用户、租户、官方版本和审批结果；数据库触发器阻止快照或最终决定被改写。

接口和版本约定：

| 身份 | 工作台路径（接在对应 `/api/v1/.../workspace` 后） | 范围与修订 |
| --- | --- | --- |
| 平台 | `assistants/{assistantID}/distribution`、`assistants/{assistantID}/versions/{versionID}/revoke` | 仅官方助手；使用助手主修订号 |
| 租户 | `official-assistants`、`official-assistants/{assistantID}/settings` | 仅获授权的官方助手；设置首次修订为 0，之后使用返回的租户设置修订号 |
| 租户、用户 | `assistant-catalog` | 返回本人私人有效版本、本租户发布版本和已启用的官方接受版本；不返回系统指令或未发布草稿 |
| 用户 | `assistants/{assistantID}/submissions`、`assistant-submissions/{submissionID}/withdraw` | 提交使用私人助手主修订号；撤回使用提交记录修订号 |
| 租户、用户 | `assistant-submissions`、`assistant-submissions/{submissionID}` | 用户只能看本人提交；租户只能看本租户已提交且未撤回的快照 |
| 租户 | `assistant-submissions/{submissionID}/approve`、`.../reject` | 使用提交修订号；拒绝必填原因；批准同时发布独立租户副本 |

新写接口都要求 `Idempotency-Key` 与 `X-Expected-Revision`；平台和租户写操作沿用近期认证。重试返回原操作结果，读取接口用于获取最新状态。平台移除授权会关闭受影响租户的启用设置并增加修订号；重新授权不会自动开启。发布新官方版本不改变租户已接受的版本；目录和复制均使用接受版本，被撤回的版本不能继续发现或新复制。

提交只保存模板配置，不携带会话、成果、文件绑定或密钥字段；审核响应不暴露私人源助手 ID。用户继续编辑不会改变审核快照。审批和撤回锁定同一提交记录；并发重复批准返回同一已发布助手，即使用不同请求键也不会创建第二个副本。用户删除源助手或账号时清理提交记录，已批准的租户副本保持独立。软删除保留期仍待后续生命周期任务接入。

验证覆盖：真实 PostgreSQL 下的默认关闭、接受版本固定、明确升级、版本撤回、跨租户授权隔离、移除和恢复授权、无效版本外键、分页前过滤、公开字段裁剪；提交快照不可变、私人源不可读、8 路并发审批、审批与撤回竞争、拒绝原因、注入发布失败后的完整回滚，以及物理删除清理。HTTP 测试验证三端身份、近期认证、路径与请求头绑定、首次设置修订号 0 和审批动作；迁移测试覆盖真实 48→49 升级与历史 v1→v49 完整重放。OpenAPI 增加 15 个操作，语义比较确认原有 370 个操作及 schema 定义未改变。

首次全量回归与专项测试同时运行时，PostgreSQL 在清理隔离 schema 时报告 `53200 out of shared memory`；专项用例单独运行通过。完整回归改为 `GOFLAGS='-p=2' make test` 限制包并发后全部通过，不跳过测试、不调整数据库配置。应用内的并发审批、发布和重试测试仍保留原并发数量。接口契约、前端类型、授权矩阵及模块依赖检查全部通过。

实际验证命令：

```sh
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 go test ./internal/ai/workspace/... -count=1
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 go test ./internal/db -count=1
go test ./internal/ai/transport ./internal/transport ./cmd/server
go test ./internal/ai/transport -run TestAssistantSharing -count=1
make openapi
bun run generate:api
bun run ensure:api
bun run typecheck
make check-authz
make check-module-deps
make check-schema
GOFLAGS='-p=2' make test
```

本批仅在隔离测试 schema 应用迁移，现用和生产数据库没有升级。部署按当前数据库版本连续执行至 0049，并重新应用 ownership 契约。实际会话绑定、调用前复核和原计费链路接入属于下一项 LM-04；界面继续留在 LM-08。

## LM-04 助手运行接入

- [x] 扩展既有会话创建契约，绑定助手、不可变版本及经过校验的输入字段。
- [x] 服务端生成系统指令并读取可信历史；客户端不能替换助手版本或伪造系统角色绕过配置。
- [x] 默认模型在运行者当前获准的分组内解析，无可用目标时在调用前失败。
- [x] 排队任务每次调用前复核助手状态、版本、租户启用、会话及模型权限。
- [x] 接入现有 RequestStore、异步任务、用量与结算关联，补充助手版本来源；不复制计费逻辑。项目来源随 LM-06 的项目实体接入。
- [x] 实现明确的新会话切换助手或版本；普通对话维持兼容。
- [x] 配置预览不计费；租户和用户真实试用按本人主体计费；平台管理员不借用用户凭据。
- [x] 明确受理后查询失败、流中断、取消、重试和重新生成的行为，保留已有幂等保证。

验收：助手停用后排队工作不再调用上游；查询超时和刷新不增加模型调用次数；用户重新生成才产生新的业务请求，费用可追溯到实际运行。

### LM-04 实施记录（2026-10-18）

实现文件：

- [运行用例](../../internal/ai/workspace/application/assistant_runtime.go)、[运行端口](../../internal/ai/workspace/ports/assistant_runtime.go)和 [PostgreSQL 适配器](../../internal/ai/workspace/adapters/postgres/assistant_runtime.go)：固定助手版本与输入，服务端组装指令和可信历史；只接受新内容或最后一条回复的重新生成请求；LM-08 增加最多 4 个本人文本文件的 `file_ids`。已完成的最新回复组成历史，失败、中断及被替代的回复不会混入当前轮次。
- [会话服务](../../internal/ai/workspace/service.go)和 [模型目录适配](../../internal/ai/workspace/assistant_runtime_adapter.go)：优先在当前可见分组中选择助手偏好的模型，缺失时使用可用默认项；显式指定不可用分组或模型会拒绝。旧会话维持原绑定，切换助手、版本、输入或模型需创建新会话。
- [任务处理器](../../internal/ai/console/assistant_task.go)与 [HTTP/SSE 接口](../../internal/ai/console/assistant_task_http.go)：复用通用异步引擎和 Gateway Replay，固定一次业务尝试；每次上游尝试前重新解析登录资格并复核当前权限，包括路由故障转移。
- [schema 50 迁移](../../internal/db/changes/0050_20261018_assistant_runtime.sql)：会话绑定不可变，新增运行记录、同会话单运行约束和任务 `owner_only` 标记。模板物理删除仍保留绑定标记，旧普通对话入口不能绕过。
- 通用任务的 `Get/List/Cancel/DeleteTerminal` 对助手任务应用所有者限制；分页前过滤，禁止以其他用户的任务充当游标。任务响应裁剪系统指令、输入快照和原始上游错误。

接口约定：

| 接口 | 输入与行为 |
| --- | --- |
| `POST /api/v1/{users\|tenants}/me/workspace/chat/sessions` | 在原契约上增加可选 `assistant_id` 和 `values`。助手会话可以省略 `group_id/model_code`，普通对话仍要求这两项。响应增加 `assistant_bound/assistant_id/assistant_version_id`；不接受客户端版本选择。 |
| `POST /runtime/v1/chat/sessions/{sessionID}/tasks` | 直接登录的租户或用户 JWT；必须提供 `Idempotency-Key`。JSON 仅接受 `content` 或 `regenerate_message_id` 二选一。成功直接返回 HTTP 202 `{id,duplicate}`。 |
| `GET /runtime/v1/chat/sessions/{sessionID}/tasks/{taskID}` | 本人会话与任务双重校验；标准响应封装内返回 `{task,run?}`，排队时可没有运行记录。错误 UUID、其他会话或其他所有者返回 404。 |
| `GET /runtime/v1/chat/sessions/{sessionID}/tasks/{taskID}/events` | 返回 SSE `event: snapshot`，data 为 `{task,run?}` 完整快照；约每秒检查变化，无变化发送心跳。重新连接直接取得当前快照，终态结束连接。每轮复核查看者登录资格。 |
| `POST /runtime/v1/tasks/{taskID}/cancel` | 沿用已有取消接口。断开 SSE、刷新、重复 GET 均不取消执行，也不发起模型调用。 |

上面三个新增 runtime 路由沿用既有 chi 路由体系，不进入 Huma 导出；其身份入口由真实路由测试覆盖。OpenAPI 仍为 385 个操作，更新的是既有会话创建和返回类型，Portal 类型已经同步。

执行与费用约定：

- 队列受理成功后客户端保存任务 ID；提交响应丢失时，用同一键和相同内容重试。改变内容或重新生成需新键。幂等键有效期沿用现有任务保留策略；删除任务或到期清理后不承诺永久幂等。
- 同一会话已有任务执行时，新受理的竞争轮次会失败且不调用模型；前端应禁用重复发送并显示冲突。进程崩溃或租约失效后不自动重跑；原部分回复保留，下一轮整理中断记录。页面以 `task.status` 为执行状态依据。
- 上游流在 worker 内处理，部分文字约每 500 ms 尝试落库，查看连接仅观察快照。主动取消通过原任务引擎传播；已发生的费用继续由原结算链路处理，不因取消被抹除。
- 每次实际调用使用原任务 RequestID 与创建时间进入 Gateway/RequestStore/用量/结算，运行表只保存关联和返回费用。重新生成产生新的 RequestID 和独立费用。配置预览不经过该链路。
- 账号、助手、版本、租户启用/授权、会话和模型的资格在排队后再次复核。停用不删除用户已有历史；撤回某版本阻止其继续调用。官方升级只影响明确接受后新建的会话。

验证使用真实 PostgreSQL 隔离 schema 和真实异步引擎，上游用测试替身返回文本和费用，不调用付费模型。覆盖固定版本、官方升级与撤回、授权移除、输入校验、默认模型回退、可信历史、重新生成、同键重试、跨所有者任务隔离、并发轮次、查看断线、主动取消、执行前权限变化和 worker 崩溃；另验证 guard 经 Gateway 传递并在上游故障转移前执行，以及真实 49→50 升级、旧会话保留和删除模板后的绑定标记。

已通过的检查：

```bash
GOFLAGS='-p=2' make test
make openapi
bun run generate:api
bun run ensure:api
bun run typecheck
make check-authz check-module-deps check-schema
make check-transport-coverage
git diff --check
```

全量测试启用 `DAI_TEST_DATABASE_STRICT=1`，包含历史 v1→v50 迁移重放及结构对比、既有计费不变量测试；限制 Go 包并发以避免隔离 schema 竞争 PostgreSQL 锁内存。授权矩阵覆盖 385/385 个 Huma 操作，transport 覆盖率 28.3%（门槛 10%）。新增 HTTP 测试验证两端可省略助手会话模型参数、身份取自 JWT、客户端版本/所有者/消息注入被拒绝；新增 raw runtime 路由验证缺失登录、平台管理员和临时运维身份拒绝。并发冲突提示补充后，重新运行对应助手并发、租户试用及路由身份测试。

本批未部署、未升级现用或生产数据库。长期文件/成果由 LM-05 实施，项目来源关联随 LM-06 实体落地，旧调试正文授权收口仍在 LM-07，助手页面及重连交互留在 LM-08。下一项为 LM-05 受控文件与成果。

## LM-05 受控文件与成果

- [x] 新增持久资产归属及状态记录，将长期个人文件与现有临时公共链接生命周期分开。
- [x] 实现文件类型、大小、文本编码和上下文限制，上传落盘与元数据确认失败可恢复。
- [x] 实现认证预览、缩略图、下载；现有生图页面通过受控请求创建和回收 Blob URL。
- [x] 实现从本人已完成的助手回复或图片任务保存固定成果版本；先检查源归属，再复制字节和建立引用。
- [x] 资产整理使用可重试、幂等的后台工作，重复任务不重复保存，保存失败不重新生图。
- [x] 新网页任务使用受控媒体交付，明确历史任务迁移与旧 key URL 收口方案。
- [x] 私人素材下载不签发上游临时能力 URL；外部 API 临时文件仍按原 TTL 清理。私人库作为模型输入的适配和页面入口随 LM-08 接入。
- [x] 新增表和文件归属进入用户、租户删除流程及存储清理规则。

验收：另一个同租户用户即使知道文件 ID、缩略图 ID 或旧 URL 也不能读取受控文件；在固定保留期内，已保存成果独立于源任务读取；生成图片到期后，任务图片和已保存副本一并停止读取。文字成果与用户上传文件不适用生图期限。

### LM-05 实施记录（2026-10-18）

实现文件：

- [文件与成果服务](../../internal/ai/workspace/application/assets.go)、[应用端口](../../internal/ai/workspace/ports/assets.go)：上传校验、所有者访问、固定来源快照、幂等保存、上下文读取限制及后台整理。
- [PostgreSQL 适配器](../../internal/ai/workspace/adapters/postgres/assets.go)、[本地存储](../../internal/ai/workspace/adapters/local/assets.go)、[来源媒体适配器](../../internal/ai/workspace/adapters/media/source.go)：数据库租约、原子写入、内容校验、缩略图、历史媒体读取及清理。
- [HTTP 接口](../../internal/ai/transport/workspace_assets.go)、[后台 worker](../../cmd/server/workspace_asset_worker.go)：两端各九个操作；由现有运行角色和停机生命周期管理整理任务。
- [网页私有临时媒体](../../internal/ai/filestore/private_web.go)、[图片资源路由](../../internal/ai/console/console_image_assets.go)、[任务响应投影](../../internal/ai/imageassets/private_task.go)：新网页任务绑定文件与任务 ID，旧任务结果的 URL/Base64 不直接暴露到网页响应。
- [前端认证读取](../../apps/portal/src/platform/ai/runtime.ts)、[Blob 生命周期](../../apps/portal/src/platform/ai/images/usePrivateImageAssets.ts)：现有生图页面使用登录认证获取预览及下载，账号切换、读取失败、资源移除和组件退出时回收本地 URL。
- [schema 51 迁移](../../internal/db/changes/0051_20261018_workspace_assets.sql)：持久文件、固定成果、物理删除队列和历史网页媒体保护表；同步完整基线与期望版本。

接口约定（`W` 为 `/api/v1/{users|tenants}/me/workspace`）：

| 接口 | 输入与行为 |
| --- | --- |
| `POST W/files` | 原始二进制请求体；必填 `X-File-Name`（用 `encodeURIComponent` 编码 UTF-8 文件名，解码后最多 180 字符）、`Content-Type`、`Idempotency-Key`。返回 202 文件元数据，轮询详情等待 `ready`。 |
| `GET W/files`、`GET W/files/{fileID}` | 仅本人归属，列表使用归属绑定的稳定游标；可查看处理中或失败状态。 |
| `GET W/files/{fileID}/content` | `variant=original|preview`，可选 `download=true`；仅 ready 内容可读，返回原始字节、`private, no-store` 和 `nosniff`。图片预览为 JPEG。 |
| `DELETE W/files/{fileID}` | 软删除；仍被成果引用时返回 409，包括处于保留期的成果。 |
| `POST W/artifacts` | 必填幂等键；JSON 为 `source_kind=message|image_task`、`source_id`、`output_index`。只接受本人已完成回复/图片任务，返回 202 固定成果记录。 |
| `GET W/artifacts`、`GET W/artifacts/{artifactID}`、`DELETE W/artifacts/{artifactID}` | 本人成果分页、详情及软删除；来源 ID 只在所有者视图返回。 |
| `GET /runtime/v1/images/tasks/{taskID}/assets/{index}/{variant}` | 现有图片路由改为直接登录身份认证，检查当前账号、任务归属与有效期；旧 `?key=` 不能绕过。 |

上传及保存先在事务中预留不可变归属、校验值和幂等记录，再原子落盘并确认 `pending`。后台按 `uploading → pending → processing → ready / failed` 整理，核对大小和 SHA-256 后生成最长边 512 像素缩略图；每个任务有租约和重试上限。文件写入成功但数据库确认失败时，后台可恢复；相同键重复保存复用固定字节；来源任务删除后，在图片原到期时间之前仍可重试，不能通过重试延长图片保留期。不同正文复用同一键返回 409。单次整理和写入有时间上限，后台不调用模型。

受控内容位于 `storage.data_dir/workspace`；私有临时生成图片仍由原文件服务按 TTL 清理。配置 `file_store.max_bytes` / `DAI_FILE_MAX_BYTES` 默认 32 MiB，`text_max_bytes` / `DAI_FILE_TEXT_MAX_BYTES` 默认 1 MiB，`max_pixels` / `DAI_FILE_MAX_PIXELS` 默认 4000 万像素。接受 PNG、JPEG、WebP、UTF-8 文本和 Markdown；文字上下文还必须满足调用者给定字符预算，超限明确拒绝。HTTP 上传请求体另有 64 MiB 硬上限。拆分 `control-api/gateway/worker` 时须挂载同一持久数据目录；当前适配器不是对象存储。

文字成果与用户上传文件软删除保留 30 天；生成图片到期后直接清理，不享有额外三十天回收站延期。失败或未完成上传满一天可回收。删除用户状态或物理删除用户/租户后，清理队列独立保留，不会随账号外键丢失；队列默认等待一小时再删除字节，避免与在途写入冲突。账号禁用立即阻止新读取。项目引用、分享撤回和回收站恢复将在 LM-06 接入，届时清理必须同时检查项目引用。

历史迁移只保护能证明归属的网页文件：任务所属有效主体、匹配的 `media://` 引用、文件创建时间，以及历史 URL 的已签发令牌哈希须同时匹配；只提供一个资产 ID 不能将他人的 API 文件导入。匹配后撤销旧公开能力链接并绑定任务。已知旧临时图片 URL 登记为私人资源，公开 key 路由拒绝读取。无法归属的文件不进入个人库，仍遵循原临时保留期；上游站点已发出的 URL 无法由本站撤销。迁移不自动把临时图片提升为长期成果，用户须显式保存。外部 API 的临时媒体契约保持兼容。

私人文件目前没有可公开访问的下载 URL，也未启用要求 URL 输入的上游转交。后续模型输入应优先使用认证后读取的内联数据或 multipart；若必须转交临时 URL，应另加绑定用途和短有效期的出口，不能复用私人下载路由。`ReadText` 已提供所有者校验和预算限制，选择文件并绑定到助手运行的完整交互已在 LM-08 完成，实际调用前仍重新检查所有者权限和预算。

验证记录：真实 PostgreSQL 隔离 schema 和临时磁盘覆盖文件类型/尺寸/编码、跨所有者访问、缩略图、同键并发、元数据失败恢复、来源快照、源任务删除后重试、用户及租户清理；迁移覆盖真实 50→51 升级、伪造资产引用拒绝、旧网页链接撤销与普通 API 文件兼容。HTTP 测试覆盖原始上传体、角色、401/403 和认证字节交付；前端测试覆盖 Blob 回收和过期请求返回；存储失败测试验证不再次调用图片模型。

已通过的检查：

```bash
GOFLAGS='-p=2' make test
bun run test
make openapi
bun run generate:api
bun run ensure:api
bun run typecheck
make check-authz check-module-deps check-schema
make check-transport-coverage
bun run validate:frontend-quality
bun run validate:portal-styles
bun run validate:portal-architecture
git diff --check
```

Go 全量测试使用 `DAI_TEST_DATABASE_STRICT=1`，包含历史 v1→v51 迁移重放、完整基线结构对比及原计费回归；数据库用例均在隔离测试 schema 运行，不调用付费模型。前端全量通过 150 个文件、469 个测试；最后的预览 URL 稳定性修正后补跑对应 Blob 测试和类型检查。中文/百分号文件名使用百分号编码传输，协议修正后重新生成契约并补跑上传 HTTP 测试。授权矩阵 403/403 操作通过，transport 覆盖率 28.3%（门槛 10%）。

本批未部署、未升级现用数据库、未重新构建嵌入式前端。完整资料库/保存成果按钮和蓝喵视觉改版仍在 LM-08；下一项为 LM-06 项目与分享。

### LM-05 补充：生成图片限时保留（schema 52，2026-10-18）

用户确认所有生成图片按后台期限清理，包括已保存成果；文字成果和用户上传文件另算。本节取代早期“已保存图片长期保留”的约定，先于 LM-06 实施。

- **后台入口**：平台运营 → 系统模块 → 生成图片保留时间。超管和平台管理员可配置；写入需要既有近期认证。默认 24 小时，允许 1–720 小时，不提供永久保留或关闭清理选项。配置保存在 `sys_settings.generated_image_retention`，记录修改者，多个实例从同一数据库读取。
- **生效范围**：网页与外部 API 的生图/图片编辑异步任务使用同一策略，从任务创建时计时。同步图片接口由本站保存的生成文件从落盘时计时。外部提供商 URL 不产生本站图片副本，其远端内容无法由本站删除。
- **固定期限**：策略修改只影响之后创建的任务；已受理任务保持原 `expires_at`。任务执行将这个期限传入文件服务，保存成果继承同一期限；重复保存、改配置、重试或后续分享都不能延长它。数据库禁止修改已保存文件的到期时间，并要求生成图片成果必须有到期时间。
- **到期行为**：任务、文件详情及字节读取立即拒绝，原图和缩略图均受限。后台分批删除任务输入/输出、临时文件、已保存图片及成果引用；不等待普通回收站保留期。用户上传的图片文件、文字成果和计费事实不纳入此项清理。
- **物理回收**：文件服务每分钟启动一轮清理，每轮最多十批、每批五百个文件、最长三十秒；持久成果由现有两秒 worker 批量回收。物理删除依赖 worker 正常运行且可能有积压，不承诺到期秒级磁盘回收。生成图片清理队列保留至少一分钟或在途处理租约结束的缓冲，防止并发写入留下孤儿字节。历史磁盘图片每五分钟检查，旧文件保留时长最多二十四小时。
- **用户提示**：生图页展示自动清理说明，每张任务卡显示到期时间；文件元数据增加 `expires_at`。用户应在期限内下载到自己的设备。

接口为 `GET/PUT /api/v1/admin/workspace/image-retention`，JSON 为 `{ "hours": 24 }`。后台策略是新生图任务和生成文件的唯一保留期来源；旧 `DAI_ASYNC_TASK_RETENTION` 仍用于其他异步任务，`DAI_FILE_ASSET_TTL` 不覆盖生成图片的固定期限，`DAI_FILE_URL_TTL` 仍可缩短外部 API 能力链接的有效期。

[52 迁移](../../internal/db/changes/0052_20261018_generated_image_retention.sql) 为存量生图任务、本站生成媒体和已保存图片补齐不超过二十四小时的期限，保留已有更早期限；不修改文字或用户上传文件。已超过期限的历史图片在升级后不可读，由 worker 回收。因此正式升级前需通知用户下载要保留的历史图片。本轮只在隔离测试 schema 验证，未执行现用库升级或删除现用图片。

实现入口：[保留策略服务](../../internal/ai/workspace/application/image_retention.go)、[文件到期访问与清理](../../internal/ai/workspace/adapters/postgres/assets.go)、[任务期限传递](../../internal/ai/asynctask/worker.go)、[后台设置页面](../../apps/portal/src/features/platform/system-modules/ImageRetentionSection.vue)。

验证已覆盖：管理员与近期认证、配置范围与跨实例读取、网页/API 任务 TTL、过期任务不执行、文件继承任务期限、重复保存不续期、到期后原图/缩略图不可读及物理删除、文字/上传文件保留、51→52 存量升级和结构检查。前端验证配置加载/保存/失败状态和图片工作区回归。

本轮通过 `GOFLAGS='-p=2' make test`（真实 PostgreSQL 隔离 schema、严格模式、历史 v1→v52 重放及计费/支付回归）、`bun run test`（151 个测试文件、471 项测试）、`bun run typecheck`、OpenAPI 生成与一致性检查、权限矩阵检查（405/405）、依赖方向、schema 连续性、前端质量/主题 token/架构检查和 `git diff --check`。`make check-transport-coverage` 通过，覆盖率 28.3%（门槛 10%）。没有调用付费模型，没有运行发布构建或现用库迁移。


## LM-06 项目与分享

- [x] 实现个人项目创建、重命名、归档、删除、恢复和稳定分页。
- [x] 实现项目关联已有对话、成果和资料；关联双方必须同租户且同所有者。
- [x] 将助手运行关联项目来源，并让 RequestID 的用量追溯显示该来源；项目关联不能扩大正文访问权限。
- [x] 实现成果版本选择器及授权预览，分享只读、接收者限同租户有效终端用户。
- [x] 分享详情不包含源提示词、会话、未选版本、私人文件名或可越权的来源链接。
- [x] 附件读取绑定接收者、成果版本和明确文件引用；复用存储字节不能扩大授权范围。
- [x] 实现到期、撤回和接收者禁用后的访问拒绝，包括内容、缩略图和下载。
- [x] 回收站默认三十天；删除撤销分享，恢复不恢复旧授权。生成图片到期优先，不因项目引用、分享或回收站延长保留。
- [x] 图片分享的有效期不超过图片 `expires_at`，文件到期后所有接收者一并拒绝访问。
- [x] 删除项目只清理其关联；被其他本人项目引用的独立资料不被误删。
- [x] 分享界面说明已下载副本无法远程收回。

验收：受邀者能读取选定成果，但不能编辑、执行来源助手、查看原始会话或继续授权；撤回后新请求全部拒绝。

### LM-06 实施记录（2026-10-18）

本批交付个人项目、定向只读分享、回收站的可调用后端，成果版本选择/确认组件，以及现有个人费用详情中的项目来源。新的项目、成果和接收分享页面及导航仍统一由 LM-08 接入；本批没有提前开放空页面入口。

- [项目与分享服务](../../internal/ai/workspace/application/projects.go)、[应用端口](../../internal/ai/workspace/ports/projects.go)、[项目仓储](../../internal/ai/workspace/adapters/postgres/projects.go)及[分享仓储](../../internal/ai/workspace/adapters/postgres/artifact_sharing.go)：仅终端用户个人范围，写操作与幂等结果同事务提交，项目修改和撤回采用修订检查。列表在归属/授权过滤后按稳定游标分页。
- [schema 53](../../internal/db/changes/0053_20261018_workspace_projects.sql)：项目、关联、成果授权、内容操作结果四张表；复合外键绑定同租户、同用户和同一成果文件，触发器保护授权绑定及运行来源。平台/租户管理身份不自动获得私人内容。
- [HTTP 接口](../../internal/ai/transport/workspace_projects.go)：在用户工作台增加 18 个操作。分享读取使用独立的接收者接口，不能借用所有者文件路由；原图、预览和下载都检查当前授权，读取磁盘后再复核。响应不含来源消息、会话、私人文件名或未选版本，文件响应使用通用名称、`private, no-store` 和 `nosniff`。
- [分享窗口](../../apps/portal/src/features/ai/projects/ArtifactShareDialog.vue)：选定成果、填写同租户接收者 ID、预览实际文字或图片后确认。改变选择会使预览失效；未知结果重试复用原幂等键；退出/切换身份/到期会清理本地图片预览。父页面在 LM-08 传入本人可选成果及当前身份。
- 助手运行接受可选 `project_id`，开始执行及每次上游调用前校验项目和会话关联；项目来源不可改写。原 RequestID 和计费流程不变。[费用详情](../../apps/portal/src/features/ai/usage/UsageDetailWorkspace.vue)仅在用户端查询、显示本人项目来源；平台和租户端不查询私人项目名称。

所有新路径都位于 `/api/v1/users/me/workspace`：

| 路径 | 行为 |
| --- | --- |
| `GET/POST projects`、`GET/PATCH projects/{projectID}` | 创建、详情、重命名；列表通过 `state=active/archived` 分开分页 |
| `PUT projects/{projectID}/state` | 在 active/archived 间切换，或软删除为 deleted；恢复只能走回收站 |
| `GET/POST/DELETE projects/{projectID}/items` | 查询、关联或解除本人 thread/artifact/file；删除关联不会删除资源 |
| `POST artifact-grants/preview`、`POST/GET artifact-grants` | 预览固定成果和实际到期时间，确认授权，查询本人发出的授权 |
| `POST artifact-grants/{grantID}/revoke` | 所有者撤回；旧授权不可复活，续期须重新确认并签发新授权 |
| `GET shared-artifacts`、`GET shared-artifacts/{grantID}` | 接收者查询当前有效授权；列表不返回文字正文，详情仅含选定快照 |
| `GET shared-artifacts/{grantID}/files/{fileID}/content` | 严格绑定授权和文件，支持 original/preview 与 download |
| `GET trash`、`POST trash/{kind}/{id}/restore` | 本人 project/artifact/file 的三十天回收站；图片以更早的原期限为准 |
| `GET requests/{requestID}/project` | 本人助手运行的项目来源；无关联或无权访问均为 404 |

新写操作要求 `Idempotency-Key`，预览除外；修改项目、项目关联、撤回和项目恢复还要求当前 `X-Expected-Revision`。不可变成果/文件恢复只需幂等键。幂等记录保留三十天，重试返回原操作结果，读取接口用于确认当前状态；不会因重试恢复已撤销的授权。分享有效期可选 1/7/30 天，图片授权截断到源文件期限，不能续期图片。

删除项目立即隐藏其内容关联并撤销以该项目为来源的分享；三十天后只清理该项目的关联记录，不删除独立文件或其他项目资料。恢复保留原关联，但不恢复授权，也不恢复另行删除的成果。解除项目中的成果关联同样撤销以此项目签发的授权。仍被项目引用的独立资料不能直接删除，应先解除关联；成果删除满三十天后清理快照记录，底层文件如仍被项目直接引用则保留。生成图片到期无条件优先，级联清除成果、关联和授权，原图与缩略图进入已有物理清理队列。用户软删除、用户/租户物理删除同样覆盖新增资源。

验收覆盖：8 路竞争修改、幂等重试、跨用户/租户/管理员拒绝、数据库直接插入外来关联失败、只读快照及附件绑定、接收者停用、授权到期、撤回期间的磁盘读取、成果/项目删除与恢复、项目解除后重新关联、三十天窗口、图片期限截断与实际字节回收、其他项目资料保留；真实助手 worker 证明外来、未关联和调用前删除的项目不会调用模型或计费。迁移验证真实 52→53 与完整历史链。前端测试验证选择变更、迟到响应、重试幂等、图片预览回收及费用来源展示。

接口测试同时发现并修复原文件下载参数未绑定的问题：Huma 不展开未导出的匿名嵌入类型；现在文件 ID、项目 ID、授权 ID 均使用导出的参数类型，并验证实际传入服务的路径 ID。

完整后端回归、真实 52→53 和 v1→v53 迁移重放已通过；前端 152 个文件 / 478 项测试通过。OpenAPI 与授权矩阵为 423/423 个操作，类型、依赖、schema、样式、架构和前端质量检查通过；Transport 覆盖率 28.3%，超过 10% 门槛。

首次全量回归发现 SQL 静态准备检查无法读取拼接语句，以及一个旧数据库测试遇到 `53200 out of shared memory`；新增写语句已改为完整参数化 SQL，随后以既定 `-p=2` 完整重跑通过，未跳过测试或调整数据库配置。

实际执行：

```sh
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 go test ./internal/ai/console -run TestAssistantProject -count=1 -v
go test ./internal/ai/transport -run 'TestWorkspaceProjectsHTTP|TestWorkspaceAssetHTTP' -count=1
GOFLAGS='-p=2' make test
make openapi
bun run generate:api
bun run ensure:api
bun run typecheck
bun run test
bun run validate:frontend-quality
bun run validate:portal-styles
bun run validate:portal-architecture
make check-authz check-module-deps check-schema
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 make check-transport-coverage
git diff --check
```

本批仅在隔离测试 schema 中执行迁移，未升级现用数据库、构建嵌入前端或部署。下一项为 LM-07 调试正文与访问审计。

## LM-07 调试正文与访问审计

- [x] 实现资源所有者主动授权指定管理员、目标内容和有效期，默认三十分钟、最长一小时。
- [x] 调试采集入口和正文读取入口同时验证授权；宽泛租户、Key 或模型过滤不能覆盖未授权个人数据。
- [x] 检查运行列表、任务详情、原始错误、请求追踪、日志和导出，元数据接口不附带私人正文。
- [x] 撤回或到期后停止新采集和读取，访问事件写入审计但不复制正文。
- [x] 历史无授权正文维持不可读并按保留期清理；补充旧诊断客户端的明确错误提示。
- [x] 用户端展示有效授权与撤回入口；平台管理员只查看授予自己的内容范围。

验收：平台管理员和超管均无法通过旧调试入口或原始错误字段读取未授权内容；授予管理员甲的授权不适用于管理员乙。

实现说明：

- schema 54 增加指定对象授权、幂等操作、独立调试快照、采集授权关联和只存元数据的访问事件。创建默认 30 分钟、最多 60 分钟；文件/成果授权同时受原图片期限约束。删后恢复不会重新激活旧授权。
- 正文服务对当前所有者、指定管理员、账户状态和对象期限进行复核，下载完成后再次检查。读取成功必须先记审计；审计不可用时不返回正文。列表和访问记录按当前所有者或被授权管理员分页隔离。
- 采集在请求执行前取授权，完成后再次检查。网页会话绑定来自服务端已校验的 context，外部会话 ID 无法扩大采集范围。任务和助手运行通过已存储的所属关系匹配。调试快照不保存系统指令、凭据、内嵌图片或媒体 URL，最多 1 MiB；授权失效即不可读，最多保留 1 小时。
- 旧宽泛采集入口返回 410；旧正文读取要求 `grant_id` 和近期认证，历史未授权数据保持不可读并继续按原保留期清理。运营详情、上游统计、重试轨迹和日志不再附带原始错误正文；旧审计兼容路径只提交元数据。租户可见的历史 API 用户任务仅返回运营信息，不能读取或删除、取消他人的内容。
- 三端个人中心新增按需打开的「隐私与调试授权」。所有者从自己的最近会话、任务、文件或成果中选择，核对具体范围后授权；支持撤回和访问记录。管理员只列出授予自己的授权，正文读取使用近期认证；请求详情选择授权后才能读取相应采集快照。完整蓝喵工作台导航继续在 LM-08 实施。
- 页面在身份切换、关闭、到期时丢弃本地预览，忽略迟到响应，读取期间定期复核授权。创建/撤回的重试保持幂等键。文件仅通过认证接口下载，生成图片原清理时限不变。

验收已通过：真实 PostgreSQL 验证跨角色/跨所有者拒绝、默认与最大时长、图片到期截断、指定管理员绑定、非追溯采集、伪造会话 ID 拒绝、运行中撤回、下载读取期间撤回、访问审计失败不返回正文、账户停用、删除后恢复不复活授权、任务绑定及过期快照清理。HTTP 测试验证身份、近期认证、授权 ID、写入幂等/版本头及缓存策略。前端验证确认范围、修改失效、幂等重试、撤回、身份切换、迟到响应、到期清空及旧入口移除。

完整 `GOFLAGS='-p=2' make test` 通过，包含 53→54 与 v1→v54 的真实数据库迁移重放；随后补充控制台/worker 日志字段收口，相关日志与任务权限专项再次通过。前端 153 个文件 / 482 项测试通过；类型、435/435 项接口契约与授权矩阵、模块依赖、schema、前端质量/样式/架构、`git diff --check` 均通过；Transport 覆盖率 28.3%，高于 10% 门槛。

本轮实际执行：

```sh
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 GOFLAGS='-p=2' go test ./internal/ai/workspace/adapters/postgres ./internal/ai/adapters/postgres ./internal/ai/transport ./internal/ai/serving -run 'TestDiagnostic|TestDebug|TestLogUpstream|TestAuditFinalizer|TestExecutePersists' -count=1
GOFLAGS='-p=2' make test
GOFLAGS='-p=2' go test ./internal/ai/console ./internal/ai/asynctask -run 'TestConsoleLogsExclude|TestTaskOperationalView' -count=1
make openapi
bun run generate:api
bun run ensure:api
bun run typecheck
bun run test
bun run validate:frontend-quality
bun run validate:portal-styles
bun run validate:portal-architecture
make check-authz check-module-deps check-schema
DAI_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/dai_test?sslmode=disable' DAI_TEST_DATABASE_STRICT=1 GOFLAGS='-p=2' make check-transport-coverage
git diff --check
```

本批仅在隔离测试 schema 执行迁移，未升级现用数据库、构建嵌入前端或部署。下一项是 LM-08 蓝喵品牌与三端页面。

## LM-08 品牌与三端页面

- [x] 制作蓝喵应用标识与欢迎区素材，集中配置品牌默认值，并保留既有租户品牌覆盖。
- [x] 在 DsUI token 中落实用户蓝白、租户蓝、管理员紫；同步设计系统说明，页面不硬编码颜色。
- [x] 重构用户工作台，连接助手、最近项目和任务；费用保留可查入口。
- [x] 实现用户助手列表、编辑抽屉、来源标记、版本信息和复制、提交操作。
- [x] 实现租户自有助手、官方启用及版本升级、模板审核页面。
- [x] 实现平台官方助手配置、发布范围、版本和内容授权页面。
- [x] 实现个人项目、资料、成果、分享、回收站与数据访问页面。
- [x] 通过 `portalModules.ts` 注册页面能力；保留旧对话、生图、账户、套餐与开发者入口。
- [x] 使用 `PortalPagePanel` 和现有 DsUI；空态、保存失败、发布冲突、无模型、权限撤回均有真实交互。
- [x] 未完成的画布和流程入口不进入正式用户导航；第一期生图仍使用现有工作区。

验收：用户无需理解 Token、Provider 或 API 格式即可完成首个助手任务并保存成果；四类身份看到的导航和接口权限一致，桌面与手机均能完成主要操作。

### LM-08 实施记录（2026-10-18）

本批交付可操作的蓝喵三端界面，而非仅静态原型。默认名称、图标和欢迎区素材集中在 `shared/brand`；保留已有租户名称、图标配置。DsUI 用户端与租户端使用蓝色，管理员使用紫色，深色外观跟随设备设置，所有页面颜色仍取 token。

- 用户首页以输入任务、常用助手、最近项目和继续会话为主，保留费用、普通对话、生图、套餐、账户和 API 密钥入口。普通对话列表过滤绑定助手的会话，助手会话使用独立任务页；任务详情提供返回对应助手会话的入口。
- 原统计概览继续保留：管理员的仪表盘、业务概览、用量分析、成本分析、运维监控，以及租户的业务概览、经营分析仍使用原页面。用户原统计页位于 `/customer/usage/overview`，在“我的服务”显示“用量概览”，首页“用量与费用”直达此页，页内可转入使用记录。入口兼容核验通过 48 项相关单元测试和 4 项桌面/手机浏览器用例；完整发布兼容验收仍属于 LM-09。
- 三端助手页接入草稿、发布/保存固定版本、历史分页、复制、停用、归档、来源筛选；用户可提交固定配置，租户可审核、启用官方版本和明确接受更新，平台可设置授权范围与撤回版本。所有者管理 DTO 增加 `allow_copy` 回显，编辑时保留已有复制权限。
- 助手运行页固定会话版本，检查可用模型，使用原异步执行接口；轮询原任务恢复进度，未知提交结果复用幂等键；付费提交前将会话 ID 写入 URL，刷新后先找回原任务，正文不写入 URL 或本地持久存储。普通重连、保存失败重试不会重新调用模型。提供取消、重新生成、实际费用、保存成果并加入所选项目和显式转入生图页的入口；转入生图仅填入可编辑提示词。
- TXT / Markdown 输入从本人文件列表选择，最多 4 份。运行请求只携带 `file_ids`；后端经 `AssetLibrary.ReadText` 在受理、执行及每次上游尝试前重新验证归属、就绪状态和预算。消息与文件合计不超过 12,000 字，文件文本作为用户参考资料组装，不可替换系统指令。成功开始后文字作为本人会话消息保留；删除原文件不会隐式删除会话，重新生成使用该会话中的文字快照。
- 个人项目支持创建、重命名、归档、引用本人对话/文件/成果和移入回收站；资料库支持上传、就绪状态、认证预览与下载、保存成果、定向分享、撤回、接收分享和恢复尚未清理的内容。接收者只经授权读取固定成果，不读取源会话；预览到期或权限失效会清空。
- 原生图页增加保存成果。所有生成图片继续遵守后台保留期限，项目引用、分享和保存均不续期；用户界面显示到期提示，下载仍重新认证。
- 三端数据访问页接入已有指定管理员诊断授权与访问审计，管理身份不因此获得用户私人内容。所有新入口统一注册于 `portalModules.ts`，没有加入未实现的画布或流程入口。
- 修复壳层路由 `out-in` 淡出过渡导致导航后空白的问题，按路径切换页面实例，隔离旧页面的未完成读取。

验证：

- `TestAssistantOwnedTextFilesRecheckedBeforePaidAttempt` 在隔离 PostgreSQL schema 验证本人文件、同租户他人文件、输入超额、排队后删除和上游尝试前删除；拒绝路径没有上游调用或费用，重复提交沿用原任务。
- `go test ./internal/ai/console ./internal/ai/workspace/... ./internal/ai/transport ./cmd/server -count=1` 使用真实 `dai_test` 和 strict 模式通过；不并行启动第二组数据库套件。
- 前端 **154 个文件 / 486 项单元测试**、TypeScript、**435 个 OpenAPI 操作**生成契约、架构、源码样式、Go 依赖方向和质量门禁通过。独立构建输出到 `/tmp/dai-lm08-build`，构建后样式和包体积门禁通过；未改写嵌入前端产物。
- 完整 Playwright 回归 **58 项通过**；随后新增刷新恢复和项目关联失败重试的用例，蓝喵专项 **18 项再次通过**。桌面与 Pixel 7 用例验证任务提交/保存重试、项目跳转、文件上传与撤回预览、四类角色管理、编辑冲突和深色外观；首页亮/暗主题通过 axe 可访问性检查。浏览器数据和模型结果使用明确的测试 fixture，不调用收费服务。

验证日志：`/tmp/dai-lm08-backend.log`、`/tmp/dai-lm08-e2e-full2.log`、`/tmp/dai-lm08-e2e-final3.log`、`/tmp/dai-lm08-build-final.log`。本轮一并修正了旧浏览器 fixture 的菜单文案、已移除状态字段和即时完成的支付模拟；没有修改支付或路由策略业务逻辑。

本批无新增 schema 迁移；未升级现用或生产数据库、未部署、未调用真实收费模型。下一项为 LM-09 发布开关、迁移与目标环境验收。画布与流程继续留在后续阶段。

## LM-09 迁移兼容与发布验收

- [ ] 为每次 schema 变更同步 `init.sql`、连续 forward-only 迁移与 `schema.go`，更新 ownership 和迁移检查清单。
- [ ] 在空库与生产版本副本分别验证初始化、升级和约束，不使用删库方式验证生产迁移。
- [ ] 对历史会话保留原归属，不自动将租户自身会话分配给某个用户。
- [ ] 仅导入有明确归属的历史媒体，验证持久副本后再切换网页读取方式；通用外部 API 保持兼容。
- [ ] 验证 `all` 与拆分的 `control-api/gateway/worker` 拓扑，持久文件在服务间可读取。
- [ ] 新资源入口使用可关闭的发布开关；关闭入口仍保留数据、结算和必要清理能力，回滚不删除新表。
- [ ] 更新品牌相关部署展示、隐私说明和数据保留说明；不顺手重命名 Go module 或现有环境变量。
- [ ] 完成下表的拒绝路径、收费路径和浏览器验收，再发布第一期。

### 本地预验收记录（2026-10-18）

本轮只验证本地代码和隔离数据库，没有部署、升级现用数据库或调用真实收费模型/支付接口。现用本地 `dai` 数据库仍为 v43，代码目标为 v54，因此不能只替换二进制而跳过数据库升级。

- 前端 154 个测试文件、486 项测试通过；类型、源码样式、架构和质量检查通过。
- 桌面与手机共 64 项浏览器回归通过；另外对 `/tmp/dai-local-verify-portal` 中的正式构建产物执行 4 项新旧主流程检查，全部通过。浏览器使用模拟 API，不能代替真实 Provider 和支付回调验收。
- Go 全量回归在真实 PostgreSQL/Redis 下以 `DAI_TEST_DATABASE_STRICT=1` 执行，2132 个测试条目（含子用例）通过。默认跳过的账务并发压力测试、旧代理配置密码保留测试已单独启用并通过；后者使用新建的隔离数据库。128 笔同租户并发结算验证余额与债务守恒。
- 从现用本地 v43 数据库做只读备份，恢复到临时数据库，使用正式 `schema_release.sh` 执行 preflight、migrate、verify，顺序应用 v44–v54。账户、租户、API Key、会话、消息、资金账户、额度批次、账本、充值订单、结算记录共 10 类表的原有字段内容指纹一致；目标版本为 v54，源库保持 v43。临时数据库和含数据的备份副本均已清理。
- 历史 v1→v54 完整迁移链及新库初始化测试通过；53 个 forward migration、435 个 OpenAPI operation 的契约/授权检查通过，模块依赖检查通过。
- 前端构建及样式、体积检查通过，Go 服务编译通过。验证产物位于 `/tmp`，未覆盖仓库中的嵌入式前端；预览服务已停止。

日志位于本机 `/tmp/dai-local-verify-*`。这些结果不代表目标生产库已验收，也未完成新功能发布开关、拆分部署拓扑及真实 Provider/支付回调检查；上述发布条件仍需完成后再更新部署。

### 生产发布记录（2026-10-18，v0.4.0）

用户随后明确授权直接部署生产并在生产验证。部署目标沿用“优化上游账号与节点管理”的记录：`https://miao.313619.xyz`，服务器工程目录 `/home/gpt/projects/dai`。上线后用户要求自行完成业务验收，因此未继续使用管理员、租户或用户测试账号验证业务流程。

- 旧生产为镜像 `dai:0.3.27`、schema 47。从当前工作区制作独立源码快照，构建 Linux amd64 二进制与内嵌 Portal，发布版本为 0.4.0；附带全部 SQL、SBOM、来源文件哈希和校验清单。未创建分支、提交或推送，未覆盖本地原有嵌入式前端。
- 生产备份保存在服务器 `backups/pre-0.4.0-lanmiao-20261018/`，包含旧配置、二进制、镜像标识、数据库和数据目录；备份权限为私有。先将生产备份恢复到独立库，以正式发布脚本演练 47→54，核对 14 类核心表的原有字段内容指纹，再进行正式切换。
- 正式切换开始于 2026-10-18 16:59:22（Australia/Perth）。停止旧服务并确认无其他生产数据库连接，生成最终完整备份，按顺序应用 48–54。迁移后原有账户、会话、账本、上游账号、端点、模型和分组绑定等 14 类表内容校验通过，原运行角色能访问新增表。
- 先以不开放公网端口的 `control-api` 实例核验版本、页面和 readiness，再切换正式 `all` 实例。归档阶段遇到旧只读二进制不可覆盖，已替换只读归档文件并完成复制；线上新实例未回退，数据未恢复覆盖。发布文件校验一致，17:00:48 完成部署收尾。
- 生产当前为 `dai:0.4.0`、schema 54，容器 healthy、重启次数 0；健康、readiness、metrics、所有运行组件和持久存储写权限正常，观察到的结构化错误日志为 0。公网 health、Portal、API info 基础 smoke 通过，浏览器实际加载蓝喵登录页。生成图片保留策略为 24 小时，6 个官方助手种子已建立。
- 临时演练数据库及容器内备份副本已移除，服务器正式备份与完整发布包保留；临时 SSH 凭据读取脚本和连接已清理。登录后的新旧业务页面、真实模型调用与支付回调由用户验证；没有执行收费生成或支付操作。此记录不代表 LM-09 所有待办已完成。

发布包 SHA-256：`def8057442e2ac1da3902223ea0b31929205d7d4e6a9c0ac29ca291b2bf8944a`；Linux 二进制 SHA-256：`868b918ed151123d2d93363a13a1dcc9b6043cdd43eaabadb99e654fd6524ebf`。

### 生图小屏修复发布记录（2026-10-26，v0.4.1）

- 修复固定页面高度、不可收缩输入区和悬浮期限提示叠加导致生成结果、下载操作被挤压或遮挡的问题。矮窗口与窄屏改为文档滚动，期限提示只保留一处；输入区可收起，空参考图入口紧凑展示，长提示词保留展开编辑。
- 结果卡片使用明确的“下载原图”文字按钮，缩略图完整显示；预览弹窗增加下载入口并限制图片高度，参考图预览与受控生成图片分别处理。未取得可读图片时禁用下载，下载仍重新认证，不改变保留期限。
- 21 项相关单元测试通过。用户端、租户端分别在 1280×600、1024×600、1440×900、390×700、320×568、844×390 窗口下验证；每种场景实际点击列表与弹窗下载并校验图片字节，收起/展开后提示词和参考图保留。正式构建产物上的 4 项浏览器用例亦通过，类型、样式和包体检查通过。
- 发布源来自生产 v0.4.0 的文件哈希清单：1850 个未改动文件逐一匹配。只合入 4 个生图 Vue 组件及版本、变更说明，使用生产依赖锁文件构建；本地在研的演示文稿和内容页改动没有进入此次生产包。后端业务源码与生产基线相同，数据库保持 schema 54，没有执行迁移。
- 生产发布为 `dai:0.4.1`。切换前确认无排队/执行中任务；保留 `dai:rollback-images-20261026` 镜像与服务器 `backups/pre-0.4.1-images-20261026/` 配置、二进制备份。未公开端口的候选实例检查通过后切换，正式实例健康，公网版本和 Portal 文件与发布包一致。未使用生产账号执行生图或收费调用，业务验收由用户进行。
- 可复现构建源及发布包保存在本机 `.cache/releases/image-layout-20261026/`，服务器 `release/source.tar.gz` 保存本次构建源。发布包 SHA-256 为 `765cafe3f167a991e70a2d4587926dadca2e67de0cb3199b5cb104ebc6cdc5de`。

### 统一响应式排查与发布（2026-10-27，v0.4.2）

按生产 v0.4.1 页面注册表排查 67 个登录后页面入口，覆盖四种身份及 1280×600、1024×600、1440×900、390×700、320×568、844×390 六种窗口，共 540 组检查；另检查登录、注册、激活及四个法律页面，共 28 组公开页面检查。页面检查使用受控示例/空数据，详情、长输入、弹窗和下载使用专项用例；不等同于穷举所有业务数据组合。

- 首轮在 9 个路由、25 组场景发现按钮或标签裁切：平台仪表盘、业务/成本/运维概览、系统通知表单、用户充值页、租户助手入口及用户资料页。修复共用标签栏收缩、统计筛选换行、表单列布局和充值断点，最后 540 组检查均无剩余裁切或页面横向溢出。
- 专项确认聊天区会被长输入压到约 90 像素，资料预览和终端用户表单的底部按钮超出窗口，日期范围面板在矮窗口中仅约三分之一可见。现已约束共用弹窗/抽屉和日期面板尺寸，正文独立滚动、底部操作保留，聊天区维持最小可读高度。
- 移动导航独立于桌面折叠偏好，打开时显示完整标签；关闭时使用 inert 避免隐藏菜单获取焦点，支持 Escape 关闭。页面标题支持长文本换行。
- 全部日期选择器统一使用视口避让配置；窄屏日历与日期/时间输入重排，选择列表按窗口高度限制展开尺寸。浏览器验证了实际日期选择、弹窗编辑/取消、资料预览下载按钮的可达性、聊天输入和生图下载。
- 519 项前端单元测试、类型/样式/架构/构建检查通过。浏览器覆盖 88 项用例；首次完整运行 86 项通过，另外两项受旧测试对 inline-flex 的硬编码断言影响，改为验证真实视口可见性后分别回归通过。页面溢出检查使用 documentElement.clientWidth，避免移动浏览器扩张 innerWidth 后漏报。
- 新增 `bun run test:responsive`；入口清单在 `e2e/fixtures/production-responsive-routes.json`，巡检也纳入运行时新增的导航入口。结构化报告和前后截图保存在 `.cache/responsive-audit-20261026/`，发布包附带 `RESPONSIVE_AUDIT.json`。
- 生产部署为 `dai:0.4.2`，健康检查及公网版本、Portal 文件校验通过；数据库仍为 schema 54，未执行迁移。1029 个 Go 文件与上一生产基线一致，生产补丁只包含界面与回归相关改动。本地未发布功能独立保留，生产业务验收仍由用户执行。
- 旧镜像保留为 `dai:rollback-responsive-20261027`，服务器配置与二进制备份位于 `backups/pre-0.4.2-responsive-20261027/`。本次构建源与发布包位于 `.cache/releases/responsive-20261026/`，发布包 SHA-256：`f308492a6d5f8317c808994a75ce009e7355c4b4ab786d4f60197d963f1ab7f4`。

## 关键验收用例

固定测试主体：租户甲和乙各两名终端用户；每租户一个租户账号；两名平台管理员；一名超管。允许用 mock 验证 UI，但涉及归属、版本并发、幂等、文件清理与费用的结论必须包含真实数据库验证。

| 编号 | 场景 | 预期 |
| --- | --- | --- |
| A01 | 同租户用户乙替换私人助手 ID | 返回 404，不返回配置或名称 |
| A02 | 另一租户替换项目、文件、成果或授权 ID | 列表不可见，详情与下载拒绝 |
| A03 | 租户停用官方助手，再从旧会话或排队任务发起调用 | 调用前拒绝，未调用上游不计费 |
| A04 | 两个窗口同时发布相同草稿修订 | 一次有效发布，另一次返回同幂等结果或 409 |
| A05 | 保存已发布助手的新草稿但未发布 | 旧版本仍可使用，新内容不泄露到普通运行 |
| A06 | 官方发布新版本，租户尚未接受 | 新会话仍按租户已接受版本执行 |
| A07 | 同一用户提交重复审核请求、租户重复批准 | 不产生重复租户助手或重复审核副作用 |
| A08 | 用户分享成果，接收者访问源会话或其他版本 | 只读获准版本，来源和其他内容拒绝 |
| A09 | 分享到期、撤回、用户禁用或项目删除 | 后续详情、缩略图与下载均拒绝 |
| A10 | 图片已受理，客户端超时后重复提交同幂等键 | 返回既有任务，不增加上游调用或扣费 |
| A11 | 模型成功但成果落盘失败 | 保留运行结果和可重试保存状态，不再次调用模型 |
| A12 | 删除一个项目，文件仍被另一个本人项目引用 | 剩余项目正常读取，清理任务不删除仍被引用的字节 |
| A13 | 管理员从请求详情或原始错误中尝试读取未授权正文 | 只有允许的运行元数据，无正文和下载链接 |
| A14 | 用户授权管理员甲后，管理员乙访问相同正文 | 管理员乙拒绝；甲到期或被撤回后同样拒绝 |
| A15 | 旧能力链接尝试读取新受控网页资产 | 无法绕过当前身份和授权检查 |
| A16 | 在四类身份、手机及深色主题下完成主流程 | 页面无溢出，操作可键盘访问，菜单与接口一致 |
| A17 | 升级后继续使用旧对话、生图、充值、套餐及 API Key | 行为与账务保持兼容 |

## 验证命令与证据

按任务运行相关测试；不要在只修改文档时执行会改写构建产物或数据库的命令。以下是实现阶段的检查清单，不是本次已经通过的测试结果。

```sh
# 契约与边界；仅在相关实现变化后运行
make openapi
bun run generate:api
bun run ensure:api
make check-authz
make check-module-deps
make check-schema

# 前端
bun run typecheck
bun run validate:frontend-quality
bun run test
bun run test:e2e

# Go 与真实数据库集成
make test
make test-billing-invariants

# 发布前：在专用测试数据库重放迁移链，随后验证两类前端制品
make replay-schema-chain
make build
make portal-smoke
make portal-smoke-embed
```

`make test` 的数据库测试不得通过 skip 代替；迁移重放只针对隔离测试环境。新增文件下载路由及流式契约也需要进入对应覆盖率和鉴权检查，不能只检查 Huma JSON 接口。

每个任务完成时，在该任务下记录：变更文件、实际执行的命令、用例结果、已知限制和与下一任务的依赖。发布前汇总 schema 版本、构建制品、回归结果及存储配置，避免把原型演示结果当作后端权限或计费验收。

## 当前交付记录

- [x] 确认蓝喵品牌方向、工作台优先布局和三端分工。
- [x] 完成页面、助手生命周期、数据归属、接口边界和验收设计。
- [x] 对照现有代码确认线程、异步任务、计费可复用，以及文件和调试正文需要收口的范围。
- [x] 完成 LM-01 权限策略、应用契约及既有身份入口接入与测试。
- [x] 完成 LM-02 助手存储、草稿、版本与三端管理接口。
- [x] 完成 LM-03 官方授权、租户启用与版本接受、用户提交和租户审核。
- [x] 完成 LM-04 固定版本会话、可信历史、助手异步运行及权限复核。
- [x] 完成 LM-05 持久文件、固定成果、认证图片交付及清理。
- [x] 完成生成图片限时保留补充：后台配置、任务期限、已保存副本到期及实际字节回收。
- [x] 完成 LM-06 个人项目、固定成果定向分享、回收站、分享确认组件及费用来源。
- [x] 完成 LM-07 指定管理员调试授权、双重授权检查、访问审计、旧入口关闭及三端个人中心入口。
- [x] 完成 LM-08 蓝喵品牌、三端页面、助手任务与文本文件输入、手机与深色外观。
- [ ] 开始 LM-09 迁移兼容与发布验收。

当前已交付权限基础、助手管理与审核、助手运行、受控文件、个人项目与成果分享后端、调试内容授权与访问审计、schema 48–54 升级脚本及生成接口类型。现有生图页面已接入认证读取和到期提示，个人费用详情已显示项目来源，分享确认组件及个人中心调试授权入口已完成；完整蓝喵工作台及三端导航已在 LM-08 接入。本轮仅构建 `/tmp` 下的验证产物，未改写嵌入前端、升级现用数据库或部署。
