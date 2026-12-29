# 扩展开发：从第一个请求开始

[项目首页](../../README_zh.md) · [服务端 API](server.md) · [界面扩展](ui.md) · [示例源码](../../examples/extensions/)

先确定要改变什么：

| 目标 | 入口 | 需要写 JavaScript 吗？ |
| --- | --- | --- |
| 按会话轮数、用户输入或工具调用切换渠道 | [路由策略](server.md#不写脚本的路由策略) | 不需要 |
| 修改请求、筛选候选、处理响应或观察流 | [服务端 Hook](server.md#选择-hook) + 生效范围 | 需要 |
| 提供模型报价、校验渠道、运行定时任务或订阅事件 | [业务提供者](server.md#业务提供者)和[后台任务](server.md#任务事件与动作) | 通常需要 |
| 添加设置表单、独立页面或改动内置组件 | [界面扩展](ui.md) + 界面授权 | 声明式表单不需要 |

## 运行现有示例

只做管理页面？直接运行[隔离页示例](ui.md#隔离页)，无需配置渠道、转发绑定或上游密钥。下面演示服务端的字段改写。

[最小字段改写扩展](../../examples/extensions/minimal-field-rewrite/README.md)在协议转换和渠道参数处理之后修改发往上游的 JSON。它把 `temperature` 设置为 `0.2`，并移除存在的 `unsupported_option`。离线验证不需要上游密钥。

### 1. 放置扩展包

在**运行 Octopus 的机器**上，把示例的整个 `minimal-field-rewrite/` 目录复制到扩展根目录。默认根目录是配置文件旁的 `extensions/`。使用[仓库 Compose](../../docker-compose.yaml) 时，在宿主机操作 `./data/extensions/`，容器看到的是 `/app/data/extensions/`。

```text
data/extensions/
└── minimal-field-rewrite/
    └── 1.0.0/
        ├── manifest.yaml
        └── main.js
```

本地开发也可以从仓库根目录启动 `go run main.go start --extensions-dir ./examples/extensions`，直接读取示例。先按[源码运行说明](../deployment.md#从源码运行)构建前端。此参数会**替换**默认扫描目录，建议配合独立的开发配置和数据库使用。

打开管理面板「扩展 → 可用扩展」。进入时会扫描目录，新增文件后可以点「重新扫描」。扫描只解析清单、检查文件和计算摘要，不会安装或运行脚本。

### 2. 离线测试

在「扩展 → 离线测试」选择手动输入。填写扩展 ID `minimal-field-rewrite`，未安装时在高级选项中指定版本 `1.0.0`。阶段选 `onOutboundRequest`，协议选 OpenAI Chat（`openai/chat_completions`）。粘贴一份该阶段能看到的**上游请求体**：

```json
{
  "model": "demo",
  "messages": [{ "role": "user", "content": "你好" }],
  "temperature": 0.9,
  "unsupported_option": true
}
```

点「开始测试」。应得到 `rewrite_request`，原因是 `field_rewritten`；补丁后的 JSON 中 `temperature` 为 `0.2`，没有 `unsupported_option`。如果只是看到决策，仍需检查 `patch_error` 和改写后的正文。

离线测试只执行选定的 Hook，不跑整条路由链。它不发送上游请求、不扣额、不读写生产 KV。未安装时默认按清单申请的权限预览，安装后默认用实际授权。若离线能改写、上线却不生效，先检查权限和绑定。

历史请求来自仍在内存中的日志，可选择具体尝试。历史中的出站请求已经冻结，只能用 `beforeDispatch` 检查；测试 `onOutboundRequest` 要手动输入。新旧版本对比用 `compare_version`。

### 3. 让它只作用于一个测试渠道

1. 在「可用扩展」检查版本和权限。安装时选中 `request.read.outbound`、`request.write.outbound` 和 `config.read`，确认写入权限并启用服务端。清单申请权限不等于已经获批。
2. 在「生效范围」新建**渠道**绑定，选一个支持 `temperature` 的聊天模型所在渠道。先启用绑定并选择「仅记录，不干预请求」（`observe`）。
3. 用只包含该渠道的测试分组发一次[聊天请求](../../README_zh.md#发出第一个请求)。在「扩展 → 运行记录 → 审计记录」里按扩展和请求定位 `onOutboundRequest`。观察模式能看到改写决策，但不会把补丁发给上游。
4. 改为「应用扩展规则」（`enforce`）再发一次。要核对实际发出的 JSON，可在请求前短暂开启[调试模式](../deployment.md#日志与数据保留)，查看该次尝试的原始上游请求。**真实请求会消耗上游额度**。验证后关闭调试并停用测试绑定。

## 改成自己的扩展

如果希望只补默认温度，不覆盖客户端已经传入的值，另建 `default-temperature/1.0.0/`。保存下面两个文件，保留原例用于对照。

**`manifest.yaml`**

```yaml
apiVersion: octopus.extension/v1
kind: Extension
metadata:
  id: default-temperature
  name: Default Temperature
  version: 1.0.0
runtime:
  type: javascript
  entrypoint: main.js
permissions: [request.read.outbound, request.write.outbound, config.read]
hooks: [onOutboundRequest]
config:
  temperature: 0.2
configSchema:
  type: object
  required: [temperature]
  additionalProperties: false
  properties:
    temperature: { type: number, minimum: 0, maximum: 2 }
```

**`main.js`**

```js
defineExtension({
  hooks: {
    onOutboundRequest(ctx) {
      const out = ctx.outbound;
      if (!out || !out.bodyAvailable || !ctx.config) return ctx.pass();
      const body = out.body;
      if (!body || typeof body !== "object" || Array.isArray(body)) return ctx.pass();
      if (Object.prototype.hasOwnProperty.call(body, "temperature")) return ctx.pass();
      return ctx.rewriteRequest([
        { op: "add", path: "/temperature", value: ctx.config.temperature }
      ], "temperature_defaulted");
    }
  }
});
```

重新扫描，在离线测试中把 ID 换成 `default-temperature`。保留上面输入的 `temperature: 0.9` 时结果应为 `pass`；删除该字段才会补上 `0.2`。传入 `0` 同样应保留。两个示例面向同一字段，验证时请分别绑定。

## 打包和配置

- 每个版本目录放一份 `manifest.yaml`、`manifest.yml` 或 `manifest.json`。`metadata.id` 和 `metadata.version` 必须与两级目录名完全一致，`metadata.name` 不能为空。ID 匹配 `^[a-z0-9][a-z0-9._-]{1,63}$`；版本匹配 `^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,63}$`，建议用语义版本。
- 入口是包内相对路径，界面资源放到 `ui/`。不要用符号链接。清单最多 256 KiB，单文件最多 8 MiB，整个包最多 64 MiB。文件名和内容都会影响摘要；只发布运行所需文件。
- `config` 是包默认值，`configSchema` 负责校验。按「包默认值 → 实例配置 → 当前绑定覆盖」逐层**替换顶层字段**，不递归合并对象。只想让一个渠道用不同温度，在该绑定的配置覆盖中填 `{"temperature":0.5}` 即可。需要 `config.read` 才能从服务端的 `ctx.config` 读取。
- 校验支持 `required`、`properties`、`additionalProperties: false`、字段类型、数值上下界和 `enum`。比较两个数值字段可在 `configSchema` 下写 `constraints: [{left: lower, op: "<", right: upper}]`，支持 `<`、`<=`、`>`、`>=`。两端须为已声明且不同的数字字段；缺少可选项时跳过比较。安装、改配置及回滚也会复核停用绑定的覆盖值。

## 升级、回滚与迁移

**发布新版本。** 创建新的版本目录并同步修改 `metadata.version`。已发布的同 ID、同版本不能换内容，即使卸载后重装也要使用原包。安装和回滚会检查配置、权限和绑定，编译服务端脚本并对声明的 Hook 做隔离试运行。失败时保留原活动版本；已开始的请求继续使用原快照。

**回滚。** 保留旧版本目录。回滚优先恢复离开目标版本时的生效配置，权限只保留当前仍获批且目标版本仍申请的部分。回滚不恢复已撤销的界面信任，不返还已耗配额，也不回退私有 KV。状态格式变化时见[私有状态](server.md#私有状态)。

**迁移。** 扩展中心导出的配置包括实例配置、绑定和路由策略，不含脚本、授权、界面信任或实例启用状态。导入前核对包版本、摘要及目标资源 ID。缺少实例时跳过对应配置，但保留绑定。冲突时刷新并重新导出再修改。多实例共用数据库时，先向每台机器分发同一份包，再切换版本。其他实例每 5 秒检查共享修订，缺包时会标记不可用，补齐后自动重试。

**停用或卸载。** 先检查 `required: true` 的强制绑定。停用服务端、启动时使用 `--disable-extensions` 或卸载扩展后，这些绑定仍可跳过渠道或拒绝请求。要撤除规则，请先停用或删除绑定。卸载会撤销界面授权；单独停用服务端不会。界面无法使用时，访问 `/?safe-ui=1` 后撤销对应授权。

## 管理 API 速查

下列路径相对于 `/api/v1/extensions`，需管理员登录会话，不能用转发 API 密钥。写操作做同源校验，包含 DELETE 在内都要发送 `Content-Type: application/json`。

| 操作 | 路径 | 关键参数 |
| --- | --- | --- |
| 查询与扫描 | `GET /api/v1/extensions`（完整路径）、`POST /scan` | 扫描请求体用 `{}`；核对版本和 `content_digest` |
| 离线测试 | `POST /dry-run` | `extension_id`、`version`、`stage`、`protocol`、`body`；`body` 是 JSON **字符串**。默认不写审计，可显式指定 `record_audit: true` |
| 安装或切换版本 | `POST /install` | `id`、`version`、`expected_digest`、`granted_permissions`、`config`、`enable` 和 `expected_revision` |
| 启停、配置、权限、回滚 | `POST /:id/enable`、`PUT /:id/config`、`POST /:id/permissions`、`POST /:id/rollback` | 分别传 `enabled`、`config`、`permissions`、`version` 及实例修订 |
| 绑定 | `GET /bindings`、`POST /bindings`、`PUT /bindings/:id`、`DELETE /bindings/:id` | 新建默认启用，用 `enabled: false` 可先停用。修改只提交变化的字段；`match_json`、`config_override_json`、`quota_json` 是字符串 |
| 查运行记录 | `GET /audits`、`GET /metrics`、`GET /quota` | 审计可按 `request_id`、`extension_id`、`binding_id`、`candidate_id`、`dispatch_id`、`hook`、`decision` 筛选 |
| 迁移与卸载 | `GET /configuration/export`、`POST /configuration/import`、`DELETE /:id` | 导入使用导出结构；卸载检查实例修订 |

需要乐观锁的操作在 JSON 中传 `expected_revision`，DELETE 用同名查询参数。新安装传 `0`；管理实例和新增绑定用 `extension.revision`，无实例的宿主配额绑定用 `0`。改删绑定用绑定自身的 `revision`，提供者与路由策略各有独立修订。不要使用列表顶层的快照修订。遇到修订冲突（HTTP 409）先刷新核对。

安装可用最多 32 项 `trial_runs` 替代默认试运行，每项采用离线输入格式。它们共享本次发布专用的空内存 KV，按候选版本的权限读写，不连接上游、不扣额度、不写生产 KV 或试运行审计。业务提供者、事件和动作会检查函数导出，业务返回值还需在对应功能中验证。

完整定义见[清单](../../internal/extension/manifest.go)、[管理路由](../../internal/server/handlers/extension.go)和[前端请求类型](../../web/src/api/extensions.ts)。
