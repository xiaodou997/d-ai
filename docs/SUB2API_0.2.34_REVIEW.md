# Sub2API 0.2.34 对照与回归

2027-01-01。基线为 D-AI `60fef6e`；对照 [上游正式说明](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.34) 和 [0.2.33 至 0.2.34 的差异](https://github.com/Wei-Shaw/sub2api/compare/v0.2.33...v0.2.34)。两边是独立实现，不需要替换网关或升级 Sub2API 依赖。

## 先修交付与计量

| 合成输入 | 旧行为 | 预期及回归 |
| --- | --- | --- |
| Gemini `thought:true` 中间图和一张成品 | 计 2 张 | 只计成品；只有中间图时不计费。 |
| 同一候选内的图片数据及文件镜像 | 已只计 1 张 | 继续只计 1 张。相同数据的累积帧不重复计，两个候选分别保留。 |
| 同一候选的 SVG 与位图预览 | 计 2 张 | 两类数量取较大值，不把预览另收一份。两张不同位图仍计 2 张。 |
| 仅有文件引用 | 流式聚合报无图 | 原生 Gemini 可保留支持的 HTTPS 或 gs 文件引用；不访问远程文件、不因链接存在就计费。有实际图片数据的 data URI 需校验类型。只提供远程引用无法转成 OpenAI 图片时，返回 `502 image_output_unavailable`，不自动重发生成请求。 |
| Claude 工具输出相同文本、`is_error` 分别为真和假 | 均为普通结果 | 保留调用编号、工具名和错误状态；Gemini 反向转换区分非空错误与普通结果，错误标记不靠文本猜测。 |

计量单位不是实际账单。没有使用生产账号、查询历史订单或变更既有账目。候选内同时有 SVG 和位图时按预览关系保守估算；无法证明两者内容相同。裸文件链接仍不代表可交付字节。

## 再修路由与错误说明

- `/v1/messages` 先用原名选路。仅在明确缺少模型且没有优先规则时再尝试一次去尾部 `[1m]` 的名称。重新经过授权和订阅约束，只保留允许转换的 OpenAI Chat / Responses 线路。不改原始请求记录、不放开分组、不把原生 Claude 线路强行改名。
- 模型授权不满足或所有相关目标均缺少该模型绑定时返回 `404 model_not_found`。没有可用账号、目标停用、混合故障仍属于服务不可用；无分组或接口权限仍为 403。明确的模型不存在不按全局限流冷却，真实 429 与额度不足仍按原规则处理。
- 客户端可见的 HTTP 400 参数码限于 `unsupported_parameter`、`invalid_function_parameters`、`invalid_parameter`、`context_length_exceeded`。匹配结构化 `error.code`，使用固定消息；上游自由文本、内部编号和字段路径不随码透出。
- Responses 终态拒答说明和 Codex 目录 `base_instructions` 在原版本已存在，不重复移植。未据此变更 WebSocket、账号指纹、自动封禁、Responses Lite 或运维告警。

## 复测

针对模拟上游和测试账户，覆盖同步 / 流式、成功 / 失败对照、模型映射及切换、真实限流和混合故障。无新增配置、数据库迁移或第三方依赖。

```sh
go test -count=1 ./internal/ai/formats ./internal/ai/adapters/bridgefmt ./internal/ai/serving ./internal/ai/gateway ./internal/ai/commercial ./internal/ai/core/runtime
```

完整回归还需隔离的 PostgreSQL 和 Redis，按仓库 CI 的测试环境运行 `go test ./...`。不要使用生产库。上线后按请求编号核对返回类型、可交付图数、结算行及失败原因，不能凭本地合成数据自动退款或补扣。
