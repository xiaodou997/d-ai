# Sub2API 0.2.33 对照检查

2026-12-28 · D-AI 本地开发记录

**先修会影响请求交付、计量和客服判断的同类问题，再继续按实际退款日期对账。** D-AI 独立实现网关与计费，代码里没有需要升级的 Sub2API 运行时依赖。

检查依据为 [Sub2API 正式发布](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.33) 和 [v0.2.32 到 v0.2.33 的代码差异](https://github.com/Wei-Shaw/sub2api/compare/v0.2.32...v0.2.33)。以 `efc24fdc` 为终点，两个标签之间有 191 个提交，涉及 328 个文件。按影响筛选后核对了以下路径，未逐项移植或验证全部提交。

## 本次修复

| 可能遇到的情况 | D-AI 的处理和验证 |
| --- | --- |
| 客户只收到开场信息，随后断线 | Chat 和 Messages 暂存心跳、角色、空开场和用量。有效内容到达前断开可在原有重试预算内切换。一旦已发送正文、工具调用或拒答，就不重放。暂存上限仍为 1 MiB。见 [断流测试](../internal/ai/serving/stream_failover_test.go)。 |
| 上游一开始返回成功，随后提示额度耗尽 | 仅识别 OpenAI 结构化错误 `usage_limit_reached`。按限额处理，保留原 HTTP 状态，尊重恢复时间。没有恢复时间时也能切换可用账号。只有 Responses 单独发出错误事件时才额外等候后续失败快照，最多 500 毫秒。更迟才到达的用量可能缺失，不补估。 |
| 内容过滤被当成线路故障，客户看不到拒答说明 | 对 Responses 明确的 `incomplete/content_filter` 保留说明与结束原因，沿用未完成请求免扣费的规则。明确内容限制代码的 HTTP 400、403 终止本次请求，不惩罚账号。普通 403 和文本关键词不作此判断。见 [交付测试](../internal/ai/serving/response_filter_test.go) 和 [协议测试](../internal/ai/formats/refusal_test.go)。 |
| 客服误把模型限制当成余额不足 | 查单分别显示「模型服务暂时受限」和「模型因内容限制停止生成」。客户回复独立读取实际扣款。待复核时优先核账。见 [查单测试](../apps/portal/src/features/ai/usage/requestOutcome.test.ts)。 |
| 工具参数中长编号末位变化 | 对 Claude、Gemini 客户端封装及强制流式改写保留数字精度。验证过 `9007199254740993` 等嵌套数字。见 [请求改写测试](../internal/ai/clientruntime/request_numbers_test.go)。 |
| 跨协议用量缺项、推理摘要连在一起、历史消息不兼容 | 合并 Gemini 分帧报告的累计值，保留缓存与推理用量，转换到 Claude 时不把重复快照相加。分开 Responses 摘要段落，避免把无签名的历史推理重新发给 Claude。见 [转换测试](../internal/ai/formats/conversion_integrity_test.go)。 |
| 模型目录漏掉读图能力，使用记录遗漏持续推理 | 识别 `image/png` 等图片类型。实际路由到 `gpt-6.3-astra` 的 Responses 请求按明确的持续推理配置记录，查单显示「持续推理」。不调整价格和可用模型。见 [目录测试](../internal/ai/clientcatalog/accounts_test.go) 和 [查单落库测试](../internal/ai/adapters/postgres/request_read_test.go)。 |

## 保留现有处理

- **图片数量**　在[图片接口模拟测试](../internal/ai/serving/image_relay_test.go)中请求 4 张，确认 0 张时不按 4 张扣款，确认 2 张时按 2 张记录。此结论限于独立图片接口，尚未覆盖所有对话内生图工具和真实 8K 上游。
- **支付**　[回调处理](../internal/payment/service/service.go)按整数金额严格匹配，到账与更新订单状态在同一事务完成。没有增加金额容差。本地测试没有发起真实支付。
- **并发限额**　[并发回归测试](../internal/ai/routing/availability_test.go)验证较晚到达的短冷却不会覆盖已生效的长冷却。
- **其他差异**　D-AI 的 `count_tokens` 走本地估算。Chat 音频与同条文本能通过本地转换，目标模型能否接受音频仍取决于服务商。前端锁文件中 Axios 已为 1.21.0，未找到 es-toolkit 依赖。

## 本地验证

- 后端在隔离的 PostgreSQL 16 和 Redis 7 上跑完 `./cmd/...`、`./internal/...` 和 `./libs/...`，启用了账本负载测试。1,710 个顶层测试与 620 个子测试通过，另有 47 个测试及子测试通过竞态检测。
- 前端 165 个测试文件、640 项测试通过。类型检查、架构与样式检查、包体积检查、前端构建和 443 项接口契约检查通过。
- Go 服务构建、`go vet`、依赖方向与静态检查通过。没有新增数据库迁移。

## 后续顺序

1. **发布前抽查。** 用测试账号核对断流切换、限额恢复、拒答说明和同一笔费用。当前使用模拟上游与隔离的 PostgreSQL、Redis，没有生产流量验证。观察首个有效内容耗时、同笔请求尝试次数、扣费和客服看到的原因。
2. **恢复[运营计划](OPERATIONS_PLAN.md)。** 按实际退款日期核账，随后补齐开通检查与每日交接。遇到新业务需求时重新排优先级。
3. **单独评估。** 若实际启用对话内生图或 Gemini 搜索，先对照供应商账单、用量证据和合同价格，再决定是否新增计费项。多域名找回密码、搜索并发限制、账号刷新、跨账号会话延续按实际启用情况另测。本次不启用按拒答自动封号、不调整价目表和重试上限。
