# 最小字段改写扩展

本例把最终出站 JSON 的 `temperature` 设置为配置值（默认 `0.2`），并在存在 `unsupported_option` 字段时演示通过 JSON Patch `remove` 操作将其移除。不使用会话分析、KV、配额或外部网络，适用于允许该字段的聊天模型。`add` 同时支持字段不存在与已存在的请求；每个候选从自己的出站正文执行补丁。

## 加载

将 `minimal-field-rewrite/` 整个目录复制到服务启动参数 `--extensions-dir` 指定的扩展根目录，保持 `<root>/minimal-field-rewrite/1.0.0/{manifest.yaml,main.js}` 布局。只复制文件不会授权或运行脚本。

打开扩展中心的「可用扩展」，待自动扫描完成后安装 `minimal-field-rewrite@1.0.0`，显式授予 `request.read.outbound`、`request.write.outbound`、`config.read`，启用扩展后添加一条渠道绑定（`enabled: true`、`mode: enforce`），再对该渠道发起正常聊天请求。无需安装会话保护扩展。不要对不支持 `temperature` 的模型绑定本例。

## 离线检查

扩展中心的试运行可在未安装时读取这个包。选择 `onOutboundRequest`，输入完整、未截断的 JSON，例如 `{"model":"demo","messages":[{"role":"user","content":"hello"}]}`。结果应为 `rewrite_request`，补丁后的正文包含 `"temperature":0.2`。更改配置或绑定覆盖可以改变该值，范围为 `0`～`2`。

试运行不联网、不扣额度、不写真实 KV 或审计。线上出站使用已冻结的候选正文，不重复转换或追加渠道参数。

## 审计查询与保留

管理会话可通过只读 `GET /api/v1/extensions/audits` 查询，支持 `request_id`、`extension_id`、`binding_id`、`candidate_id`、`dispatch_id`、`hook`、`decision` 及分页。接口沿用管理 Cookie 认证，普通 relay API Key 不具有该权限；不提供审计修改或删除路由。

记录中的 `binding_id`、`binding_revision`、`candidate_id` 可定位当时执行的绑定与候选。`dispatch_id` 在底层 HTTP transport 接管逻辑尝试时生成，关联该候选已有决策及后续 Hook；未到达发送边界的候选保留空值。重定向属于同一逻辑尝试，该编号不表示上游已收到请求，也不等于配额账本的租约编号。

授权变更使用 `hook: authorization`，记录扩展修订及每项权限的授予/撤销；UI 授权记录实际批准的 UI 版本、界面、信任模式、授权编号与撤销修订。原因和错误使用宿主枚举；审计字段只保存允许的枚举、布尔值和有界数值，不保存补丁正文或脚本自由文本。

独立清理任务在启动及每 24 小时执行。配置键 `extensions.audit_retention_days` 默认 `30`，允许 `1`～`3650`；也可用环境变量 `OCTOPUS_EXTENSIONS_AUDIT_RETENTION_DAYS` 设置。卸载扩展与 relay 日志清理不删除审计，只有到期清理任务处理历史记录。
