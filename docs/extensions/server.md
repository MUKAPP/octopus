# 服务端扩展参考

[打包、安装与离线测试](README.md) · [界面扩展](ui.md)

## 不写脚本的路由策略

只需要按会话内容调整选路时，在「扩展 → 路由策略」保存 YAML 或 JSON。它是数据库中的 `RoutingPolicy`，不是放入扩展目录的 `Extension` 包。下面的策略让渠道 12 只处理已有工具调用与结果配对的会话；若对话无法分析也跳过该渠道。

```yaml
apiVersion: octopus.extension/v1
kind: RoutingPolicy
metadata:
  id: tool-history-only
  version: 1
  enabled: false
match:
  channel_ids: [12]
session:
  requireToolCalls: true
decision:
  missing_tool_calls: skip_candidate
  unknown: skip_candidate
```

把 `12` 改成测试渠道 ID，给分组保留一个不受此策略限制的备用渠道，再在表单中启用。策略在 `beforeDispatch` 基于候选的出站会话判定。决策支持 `pass`、`defer_candidate`、`skip_candidate` 和 `reject_request`；最后一项直接拒绝整个请求（429）。

- `identity: auto` 要求可信会话，`header:请求头名` 检查指定的非敏感头。身份条件不满足或无法分析时取 `unknown`，默认放行。
- `minTurns` 默认统计 `assistantActionTurns`，小于阈值时取 `before_min`；`maxTurns` 默认统计 `assistantTurns`，达到正数上限时取 `at_max`。可用 `minTurnMetric`、`maxTurnMetric` 指定这两种指标。先检查上限，再检查下限。
- `minUserMessages` 比较估计的用户输入数，`requireToolCalls` 要求至少一组已配对工具调用。对应决策 `insufficient_user_inputs` 和 `missing_tool_calls` 省略时沿用 `before_min`。

## 选择 Hook

服务端使用 goja。把依赖打包为一个普通 JavaScript 入口，顶层只调用一次 `defineExtension({ hooks, providers, actions, events })`，只写需要的部分。每次调用使用新的运行时。用同步函数返回可序列化的值，不依赖 Node.js、浏览器 API、网络请求、异步回调或跨调用全局变量。

下表的字段和方法都在 `ctx` 上。所有 Hook 都能返回 `ctx.pass()`。表中的「拒绝」表示 `reject_request` 或 `stop`。需要改写时**返回决策**，直接给 `ctx` 的字段赋值不会改动真实报文。

| Hook | 何时调用、读什么 | 除放行外能做什么 |
| --- | --- | --- |
| `onRequestReceived` | 解析前的 JSON，`inbound.rawBody` | `rewriteRequest`、拒绝 |
| `onRequestParsed` | 标准化之后，`inbound.normalizedRequest` | `rewriteRequest`、拒绝 |
| `onSessionResolved` | 分组与会话已确定，`session` | 拒绝 |
| `beforeRoute` | 遍历前，`candidates` 为可选渠道摘要 | `rankCandidates`、按 `skipChannelIds` 跳过、拒绝 |
| `beforeCandidate` | 当前候选，`route` 含渠道、Key ID 和上游模型 | 跳过、延后、拒绝 |
| `beforeOutboundTransform` | 候选自己的标准化请求，尚未转为上游协议 | `rewriteRequest`、拒绝 |
| `onOutboundRequest` | 转换和渠道参数处理后的 `outbound.body`、`outbound.headers` | `rewriteRequest`、`rewriteHeaders`、跳过、拒绝 |
| `beforeDispatch` | 已冻结的最终出站请求 | 跳过、延后、`reserve_quota`、拒绝；不能改写 |
| `onOutboundResponse` | 非流式上游响应，`response.body`、`response.statusCode` | `rewriteResponse` |
| `onStreamEvent` | 单个流事件，`streamEvent.data`、`type`、`index`、`isTerminal` | `rewriteEvent`，终态只读 |
| `onAttemptFinished` | 一次尝试结束，`attempt.status`、`durationMs` 等 | 仅通知 |
| `onError` | 尝试失败，`error.retryable`、`error.responseCommitted` 等 | 建议 `retry`、拒绝 |
| `onRequestFinished` | 整个请求结束，`result.success`、`result.durationMs` | 仅通知 |
| `onTaskTick` | 独立的定时任务，`task.name`、`task.intervalSeconds` | 仅通知 |

### 常见任务与权限速查

| 目标 | Hook | 读写所需权限 | 绑定建议 |
| --- | --- | --- | --- |
| 按入站 JSON 改写模型别名 | `onRequestReceived` | `request.read.raw`、`request.write.raw` | 网关密钥或全局；此时还没有分组 |
| 根据会话给候选排序 | `beforeRoute` | `session.read`、`route.filter` | 分组；传渠道 ID，不传下标 |
| 删除某供应商不支持的字段 | `onOutboundRequest` | `request.read.outbound`、`request.write.outbound` | [绑定该渠道](README.md#3-让它只作用于一个测试渠道) |
| 检查最终请求并显式预留额度 | `beforeDispatch` | `request.read.outbound`、`quota.reserve` | 绑定需配置配额；请求已冻结 |
| 读取并改写上游非流式响应 | `onOutboundResponse` | `response.read`、`response.write` | 渠道；不改变原始计费用量 |
| 读取并改写流事件 | `onStreamEvent` | `stream.read`、`stream.write` | 渠道；不能改写终态 |

表中只列出相应操作的权限。读取 `ctx.config` 另需 `config.read`，拒绝请求另需 `route.reject`。入站改写后宿主仍会校验模型权限。一个请求可能尝试多个候选，每次分别处理出站请求。

## 权限与上下文

基本信息包括 `requestId`、`apiKeyId`、`clientProtocol`、`requestModel`、`requestType`、`stream` 和 `patchContext`。`originalModel` 和各阶段对象按实际情况提供。**读权限与写权限独立**，在清单的 `permissions` 里申请，并由管理员授予。

| 对象或动作 | 权限 |
| --- | --- |
| `inbound.rawBody` | `request.read.raw` / `request.write.raw` |
| `inbound.normalizedRequest` | `request.read.normalized` / `request.write.normalized` |
| `outbound.body` | `request.read.outbound` / `request.write.outbound` |
| 脱敏请求头、`getSafeHeader(name)` / 修改出站头 | `request.read.headers` / `request.write.outbound.headers` |
| `response.body` / `streamEvent.data` | `response.read`、`response.write` / `stream.read`、`stream.write` |
| `inbound.conversation` / `outbound.conversation` | `conversation.read.inbound` / `conversation.read.outbound` |
| `session` / `config` | `session.read` / `config.read` |
| 排序、跳过、延后 / 拒绝或停止 | `route.filter` / `route.reject` |
| 请求预留配额 | `quota.reserve` |
| 私有 KV 读 / 写 | `state.kv.read` / `state.kv.write` |
| 周期任务 / 事件订阅 | `task.schedule` / `events.subscribe` |

先判断对象和可用标志：`inbound.rawBodyAvailable`、`inbound.normalizedAvailable`、`outbound.bodyAvailable`、`response.bodyAvailable`、`streamEvent.dataAvailable`。缺少权限、非 JSON、正文过大或历史内容截断时，不一定有正文。单个普通 JSON 正文上限为 4 MiB，传入 Hook 的上下文总量限制为 6 MiB，超限时会移除部分字段。需要统计轮次时优先申请会话分析权限，不必读取完整正文。

## 绑定与决策

只有命中启用绑定的转发 Hook 才参与该阶段。`scope_type` 支持 `global`、`channel`、`group`、`model`、`api_key`、`composite`。单资源的 `scope_id` 为 ID 字符串或请求模型名。组合条件在 `match_json` 中填写，例如：

```json
{"channel_ids":[12,13],"model_names":["demo"],"api_key_ids":[7]}
```

同一字段中的值满足其一即可，非空字段之间需同时满足。单资源 `scope_id` 会加入相应列表。`model_names` 匹配请求模型（通常是分组名），上游模型看 `ctx.route.modelName`。渠道条件不参与请求级 Hook；前两个入站 Hook 还没有分组 ID，不能靠 `group_ids` 命中。

绑定按扩展 `priority`（默认 100，越小越先，允许 0）、扩展 ID、绑定 ID 排序。`observe` 记录决策但不改变转发；脚本仍会执行，不要把它当作隔离试运行。`enforce` 应用决策。`required: true` 的强制绑定在扩展不可用时按 `on_mismatch` 跳过候选（默认）或拒绝请求。

常用返回值如下；每行表示一个独立选择：

| 目的 | 返回值 |
| --- | --- |
| 保持原请求 | `ctx.pass()` |
| 优先渠道 12、13 | `ctx.rankCandidates([12, 13], "prefer_local")` |
| 在 `beforeRoute` 过滤渠道 | `{action:"skip_candidate", skipChannelIds:[12], reason:"unsupported"}` |
| 跳过当前渠道 / 仅跳过当前 Key | `ctx.skip("not_supported")` / `ctx.skipKey("key_unavailable")` |
| 软延后当前 Key | `ctx.defer("try_others")` |
| 软延后当前渠道 | `{action:"defer_candidate", scope:"channel", reason:"busy"}` |
| 拒绝整个请求 | `ctx.reject("limit_reached", "已达到调用上限", 429)` |
| 错误后建议重试 | `ctx.retry("transient_error")` |

`beforeRoute` 使用已有的**渠道 ID**，不是候选下标。软延后在第二轮不再阻拦，硬跳过、拒绝和配额检查仍有效。硬跳过优先于延后，渠道级硬跳过优先于 Key 级硬跳过。

除 `pass` 外，决策必须带 `reason`，匹配 `^[a-zA-Z0-9._:-]{1,96}$`。用稳定的原因码，给客户端的提示放入 `message`，显式拒绝状态码为 400～599。可附加 `audit` 和数值型 `metrics`，不要写入凭据、原始请求或用户文本。

## 修改请求和响应

`ctx.rewriteRequest(patch, reason)`、`ctx.rewriteResponse(patch, reason)` 和 `ctx.rewriteEvent(patch, reason)` 使用同一种补丁数组。示例：

```json
[
  {"op":"test","path":"/stream","value":false},
  {"op":"add","path":"/temperature","value":0.3}
]
```

- 支持 `add`、`replace`、`remove`、`test`，每次最多 64 项，JSON 最大深度 32。路径使用 JSON Pointer，`~0` 表示 `~`，`~1` 表示 `/`。不允许替换根。示例要求 `stream` 已存在且为 `false`；不确定字段是否存在时先检查。向对象 `add` 可新增或覆盖字段，`replace` 和 `remove` 要求字段已存在。
- 保护路径与其父子路径不能写。`beforeOutboundTransform`、`onOutboundRequest` 保护 `/model` 和 `/stream`。响应保护 `/id`、`/model`、`/error`、`/usage`、`/usageMetadata`、`/message/usage` 和 `/response/usage`。同阶段多个扩展写入同一路径或父子路径会冲突。
- 改头用 `ctx.rewriteHeaders([{op:"set", name:"X-Mode", value:"demo"}], "set_mode")`。支持 `set`、`remove`，最多 32 项，单值最多 4096 字节。禁止访问或修改认证、Cookie、Host、Content-Length 等受保护头。要同时改正文和头，在 `rewriteRequest` 的返回对象上添加 `headersPatch` 并同时申请两种写权限。

### 超时、流式处理和重试

`runtime.timeoutMs` 默认为 50，最多 500。发送前的 Hook 执行失败默认阻断；请求级阶段无法跳过单个候选时会拒绝请求。可按阶段设置 `failurePolicy`，如 `{onOutboundRequest: fail_open}`，另支持 `fail_closed`、`skip_candidate`、`reject_request`。这是脚本执行异常的策略，不会放宽补丁校验。

流式改写每个事件共享 25 ms，每次上游尝试累计 250 ms。事件超过 64 KiB 或超出累计 8 MiB 的处理限制时原样通过。无效、冲突或超时的响应改写会被忽略，保留已有合法结果。协议 ID、类型、模型、用量、错误和终止字段受保护。不能改终态帧，也不能因一个 choice 或 block 结束就忽略后续用量。

流式 `observe` 异步读取改写前的事件副本。队列容量 32，队满、超预算或关闭时可能丢弃；检查 `stream_summary` 审计的 `stream_enqueued`、`stream_processed`、`stream_dropped`、`stream_budget_exceeded`。不要用观测事件计费。计费按改写前的上游用量，同一次尝试的累计值不会逐帧相加。

`onError` 中同时检查 `ctx.error.retryable` 和 `ctx.error.responseCommitted`。只发响应头或心跳仍可能回退；已写出响应内容或请求取消后不能重放。`retry` 是建议，每个请求最多接受两次扩展重试、同一渠道 / Key / 模型组合最多一次；冷却和熔断仍会阻止原地重试。

## 会话与配额

`ctx.session` 提供 `available`、`trusted`、`source`、`ref`。可由客户端在同一会话中稳定发送 `X-Octopus-Session-ID`。已映射的 Responses `previous_response_id` 可关联历史会话，未映射的 ID 或推断指纹不能用作硬配额身份。

会话分析可读取 `available`、`assistantTurns`、`assistantActionTurns`、`userInputEstimate`、`matchedToolCalls`、`estimatedTokens` 等。估算值可能缺失。服务配置 `extensions.client_profile` 下的 `exact_auto_user_texts`、`auto_user_wrapper_tags` 和 `trusted_source_keys` 可调整自动用户输入的识别；非空列表替换相应内置值。数据库设置 `extension_client_profile` 中显式指定的驼峰字段优先，详见[配置合并](../../internal/op/setting.go)。

在绑定的配额编辑框填写以下对象（通过管理 API 传递时编码成 `quota_json` 字符串）：

```json
{"scope":"upstreamAccount","accountRef":"team-a","maxCalls":20,"onUnknown":"skip_candidate","leaseTTLSeconds":300}
```

宿主在发送前预留，进入发送边界时扣额。已扣额的上游失败不等于没发出请求。配额按扩展、`scope:accountRef` 和会话归集：同一上游账户跨渠道共用稳定的 `accountRef`，不要用真实密钥。`maxCalls` 是正整数，租约时长不是配额重置周期。

`enforce` 绑定上的配额会自动检查，不要求脚本返回 `reserve_quota`。若显式返回 `{action:"reserve_quota", reason:"session_limit"}`，须有 `quota.reserve` 且当前绑定已配置配额。身份未知时按 `onUnknown`，达到上限时按 `on_mismatch` 处理；安装了扩展的绑定如要拒绝整个请求，还需 `route.reject`，否则跳过候选。

## 私有状态

按扩展 ID 隔离。`ctx.state` 只提供已授权且在当前环境可用的方法。单值最多 64 KiB，每个扩展最多 1000 个键。选项 `scope` 默认为 `default`，写入可设置 `ttlSeconds`。

| 调用 | 返回 |
| --- | --- |
| `ctx.state.get(key, {scope})` | `{value, version}`，不存在时为 `null` |
| `ctx.state.put(key, value, {scope, ttlSeconds})` | `{version}` |
| `ctx.state.compareAndSwap(key, expectedVersion, value, opts)` | `{swapped, version}`；版本 0 表示仅在不存在时创建 |
| `ctx.state.delete(key, {scope})` | 删除指定键 |

并发更新用 `compareAndSwap` 并检查 `swapped`。声明私有数据格式用 `stateSchemaVersion`。如果已有 KV 且格式变化，目标包的 `compatibleStateVersions` 必须列出原格式；空字符串代表旧包未声明或重装后的未知格式。宿主不执行包内数据迁移。

## 业务提供者

业务提供者不走转发 Hook 绑定。把以下片段合并到有 JavaScript 入口的清单中，再在 `defineExtension` 的 `providers` 中导出同名函数：

```yaml
providers:
  - point: channel.validate
    function: requireKey
    scope: global
```

```js
defineExtension({
  providers: {
    requireKey(ctx) {
      if (ctx.channel.keyCount > 0) return { valid: true };
      return { valid: false, message: "请为渠道配置密钥" };
    }
  }
});
```

本例启用后会校验所有渠道，请在开发环境验证。`scope` 默认 `global`，下表列出可用的额外范围。每个包同一扩展点只能声明一次。

| `point` | 额外范围 | 输入与返回 |
| --- | --- | --- |
| `channel.validate` | `channel:12` | 读 `ctx.channel` 摘要，返回 `{valid, message}`。创建时还没有 ID，仅用全局校验 |
| `model.price_quote` | `model:demo` | 读 `modelName`、`defaultFound`、`defaultPrice`，返回基础单价对象 |
| `group.rank` | `group:3` | 读 `candidates`，返回 `{order:[12,13]}`，仅保留已有渠道 ID |
| `model.discover` | `channel:12` | 读 `existingModels`、`fetchedModels`，返回 `{models, replace}` |
| `stats.dimension` | 无 | 读 `startDate`、`endDate`、`existingDimensions`，返回 `{dimensions:[{name,label,values}]}` |
| `notify.dispatch` | 无 | 读 `eventType`、`severity`、`title`、`summary`、`metadata`，返回 `{delivered, channel}` |
| `core.model.sync` | 无 | 只支持 `operation: disable`，不填 `function`。仍要提供入口并调用 `defineExtension({})`；手动同步返回 409，定时同步跳过 |

**报价规则。** `model.price_quote` 的模型名按小写匹配。返回 `input`、`output`、`cacheRead`、`cacheWrite` 中至少一个有限非负数，显式 `0` 有效。有默认价时继承省略项；没有默认价时必须提供输入、输出价，省略的缓存价为零。任一报价无效时整份回退。渠道、阶梯和时段规则继续生效。

不重叠的范围可共存。重叠时在「已安装 → 高级设置 · 内置功能与扩展」选定实现，或选内置实现。自动模式下未解决的重叠会阻止新版本激活。已选扩展不可用时回退内置，不会换成另一扩展。管理 API 为 `GET /api/v1/extensions/providers` 和 `PUT /api/v1/extensions/providers/:point`，后者传独立的 `expected_revision` 与 `extension_id`（扩展 ID、`builtin:<point>` 或空字符串恢复自动）。

## 任务、事件与动作

这些入口随服务端实例运行，不需要创建渠道绑定。以下是同一个包的清单片段与入口：

```yaml
permissions: [task.schedule, events.subscribe, state.kv.read, state.kv.write]
hooks: [onTaskTick]
tasks:
  - {name: heartbeat, intervalSeconds: 60, executionMode: single_instance}
subscriptions:
  - {event: channel.updated, function: onChannelUpdated}
actions:
  - {name: status, function: readStatus}
```

```js
defineExtension({
  hooks: {
    onTaskTick(ctx) {
      if (ctx.task && ctx.state && ctx.state.put) {
        ctx.state.put("tick", ctx.task.name);
      }
      return ctx.pass();
    }
  },
  events: {
    onChannelUpdated(ctx) {
      ctx.state.put("lastChange", ctx.occurredAt);
    }
  },
  actions: {
    readStatus(ctx) {
      return { task: ctx.state.get("tick"), lastChange: ctx.state.get("lastChange") };
    }
  }
});
```

- **任务**：`intervalSeconds` 为 1～86400，可指定 `timeoutMs`、`runOnStart`。默认 `single_instance` 由数据库租约控制一个间隔内的准入；`per_instance` 在每个实例运行，本机防重入。任务应可重复执行，崩溃后不会保证补跑。
- **事件**：`subscriptions[].function` 对应 `events` 中的函数名。参数含 `event`、`occurredAt` 和脱敏的 `payload`。异步队列可能丢弃事件，不能作为可靠账本。可订阅的事件见[事件定义](../../internal/extension/events.go)。
- **动作**：`POST /api/v1/extensions/:id/actions/status` 传 JSON 对象，函数收到 `ctx.action` 和 `ctx.payload`。上例返回最近一次任务名称和渠道更新记录，首次触发前对应值为 `null`。也可由[隔离页](ui.md#隔离页)调用。

进一步查阅：[Hook 与合法动作](../../internal/extension/hook.go) · [权限](../../internal/extension/permission.go) · [上下文](../../internal/extension/context.go) · [决策校验](../../internal/extension/decision.go) · [提供者输入输出](../../internal/extension/provider.go)。
