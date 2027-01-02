# 客户端接入与路由

[快速开始](../README_zh.md) · [部署与维护](deployment.md) · [扩展开发](extensions/README.md)

[客户端配置](#客户端怎么填) · [渠道协议](#渠道地址怎么填) · [分组策略](#选择分组策略) · [费用](#核对费用) · [日志与分析](#读懂日志与数据分析) · [错误排查](#请求不符合预期时)

## 先分清两个地址和两把密钥

假设要让客户端始终请求 `demo`，由 Octopus 选择实际供应商：

| 在哪里配置 | 地址 | 密钥 | 模型名 |
| --- | --- | --- | --- |
| Octopus 的「渠道」 | 供应商的基础 URL | 供应商签发的 Key | 上游实际支持的名称 |
| 调用 Octopus 的客户端 | 网关地址，如 `http://127.0.0.1:20001/v1` | 「设置 → API 密钥」创建的 Key | 分组名 `demo` |

在「分组」添加一个或多个「渠道 + 上游模型」组合。**分组没有启用开关**。至少启用一个成员对应的渠道和一把渠道密钥。分组名不必等于上游模型名；如果限制了网关密钥的可用模型，列表中要包含分组名。

下面用仓库 Compose 的本机地址。直接启动二进制或从源码运行时，默认端口为 `8080`。先将网关密钥放入当前终端的 `OCTOPUS_API_KEY` 环境变量，再检查该密钥能看到的模型：

```bash
curl http://127.0.0.1:20001/v1/models -H "Authorization: Bearer $OCTOPUS_API_KEY"
```

列表里有 `demo` 后，用[快速开始中的请求](../README_zh.md#发出第一个请求)验证转发。列出模型只检查分组名和网关密钥权限；即使所有成员渠道都停用，分组也可能出现在列表里。

## 客户端怎么填

| 客户端 | 配置 |
| --- | --- |
| OpenAI 兼容客户端 | Base URL 填 `http://127.0.0.1:20001/v1`，API Key 填网关密钥，模型填 `demo` |
| 使用 Responses 的客户端（如 [Codex](#codex)） | 自定义提供者的 `base_url` 同上，`wire_api` 选 `responses`，`env_key` 指向 `OCTOPUS_API_KEY`，选用该提供者和分组 |
| Anthropic Messages 客户端（如 [Claude Code](#claude-code)） | `ANTHROPIC_BASE_URL=http://127.0.0.1:20001`（不加 `/v1`），`ANTHROPIC_AUTH_TOKEN` 使用网关密钥，`ANTHROPIC_MODEL` 使用分组名 |

### OpenAI Python SDK

在已安装 [OpenAI Python SDK](https://github.com/openai/openai-python) 的环境中运行。下面的示例和命令都使用网关密钥，实际转发会消耗上游额度。

```python
import os
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:20001/v1", api_key=os.environ["OCTOPUS_API_KEY"])
reply = client.chat.completions.create(
    model="demo",
    messages=[{"role": "user", "content": "你好"}],
)
print(reply.choices[0].message.content)
```

### Codex

在用户级 `~/.codex/config.toml` 中[配置自定义提供者](https://developers.openai.com/codex/config-advanced/)。前两项放在首个表头之前，已有同名配置时修改原值。启动 Codex 的终端必须已导出 `OCTOPUS_API_KEY`；`env_key` 填变量名。

```toml
model_provider = "octopus"
model = "demo"

[model_providers.octopus]
name = "Octopus"
base_url = "http://127.0.0.1:20001/v1"
env_key = "OCTOPUS_API_KEY"
wire_api = "responses"
```

### Claude Code

按 [Claude Code 网关说明](https://code.claude.com/docs/en/llm-gateway-connect) 使用 Bearer 认证。以下 Bash 命令只影响这次启动；如果当前环境已配置其他提供者的 `ANTHROPIC_API_KEY`，先在该终端移除冲突配置。

```bash
ANTHROPIC_BASE_URL=http://127.0.0.1:20001 \
ANTHROPIC_AUTH_TOKEN="$OCTOPUS_API_KEY" \
ANTHROPIC_MODEL=demo claude
```

为编程客户端选择支持工具调用及流式输出的模型。如果客户端另选了[其他模型](https://code.claude.com/docs/en/model-config)，也要创建对应分组并授予访问权限。

### HTTP 接口与其他任务

自写 HTTP 客户端可用 `Authorization: Bearer …` 或 `x-api-key`，只传一种。网关提供以下路径：

- `GET /v1/models`：列出分组。
- `POST /v1/chat/completions`、`/v1/responses`、`/v1/messages`：对话。
- `POST /v1/embeddings`：向量。
- `POST /v1/images/generations`、`/v1/images/edits`、`/v1/images/variations`：图片。

例如分别创建 `embed-demo` 和 `image-demo` 分组，加入相应的向量模型和图片模型，并给网关密钥授权。第一个请求应返回向量，第二个请求的图片可能是 URL 或较大的 Base64 数据。

```bash
curl http://127.0.0.1:20001/v1/embeddings \
  -H "Authorization: Bearer $OCTOPUS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"embed-demo","input":"你好"}'

curl http://127.0.0.1:20001/v1/images/generations \
  -H "Authorization: Bearer $OCTOPUS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"image-demo","prompt":"一只蓝色章鱼的水彩插画"}'
```

## 渠道地址怎么填

不要在基础 URL 后再加 `/chat/completions` 等具体接口路径。下表表示**网关可选择的出站适配器**；供应商、模型及具体操作（如图片编辑）仍需支持该请求。

| 渠道类型 | 基础 URL 示例 | 对话 | 向量 | 图片 |
| --- | --- | --- | --- | --- |
| OpenAI Chat | `https://api.openai.com/v1` | Chat Completions | 支持 | 支持 |
| OpenAI Responses | `https://api.openai.com/v1` | Responses | 支持 | 支持 |
| OpenAI Embeddings | `https://api.openai.com/v1` | 不支持 | 支持 | 不支持 |
| Anthropic | `https://api.anthropic.com/v1` | Messages | 不支持 | 不支持 |
| Gemini | `https://generativelanguage.googleapis.com/v1beta` | Gemini | 支持 | 支持 |
| 火山引擎（豆包） | 按接入点填写 | 豆包 | 支持 | 支持 |
| AnyRouter | `https://anyrouter.top` | 按上游名选择 | 取决于协议 | 取决于协议 |

AnyRouter 先看**上游模型名**：以 `-cc-format` 结尾、等于 `claude` 或以 `claude-` 开头时走 Messages；否则 `gemini` 和 `gemini-*` 走 Gemini，其余走 OpenAI Responses。按对应行判断向量和图片兼容性。

容器内的 `127.0.0.1` 只指向容器自身。仓库的 Compose 配置提供 `host.docker.internal` 指向宿主机网关，宿主机上的供应商服务需要监听容器可达的地址。

## 选择分组策略

| 策略 | 适用情况 |
| --- | --- |
| 轮询 | 依次切换候选，轮流使用各渠道 |
| 随机 | 不要求固定顺序 |
| 故障转移 | 按分组内的顺序优先使用主渠道，失败后再尝试备用渠道 |
| 加权分配 | 按成员权重分配流量 |
| 倍率优先 | 优先选渠道倍率小的；倍率相同时，渠道优先级数值小的优先 |

会话保持时间设为 `0` 时，网关不读取或写入粘性记录。开启后，同一网关密钥和分组优先使用上次成功的渠道，每次成功都会刷新有效期。缩短保持时间会限制已有记录的有效期；调长时，已有记录仍按写入时的期限到期。

渠道内优先尝试累计费用较低的可用 Key。上游返回 429 后，Key 进入 5 分钟冷却；正常候选耗尽时，第二轮可重试因冷却、熔断或扩展软延后而跳过的候选。若首轮没有实际尝试且所有延后项均因熔断被拦截，网关会重开这些组合的熔断器。禁用的 Key 不参与恢复。

**限制并发**：网关密钥的并发上限按进程、按密钥 ID 生效，所有转发接口共用。`0` 表示不限。超限请求在原连接中先到先等；流式请求到结束才释放名额，重试不额外占用。调低上限不会取消已开始的请求；客户端和反向代理的超时仍生效。

## 核对费用

- 「价格」按实际转发模型管理单价。自动价格来自 [models.dev](https://models.dev)，手动定价优先。未定价、明确免费和渠道倍率为 `0` 是三件不同的事：**渠道倍率用于调度，不直接乘入费用**。
- 同一模型 ID 只保留一份自动报价。智谱优先使用 `zhipuai`，阿里云优先使用 `alibaba`；仅当对应主站返回了模型列表且其中没有该 ID 时，才分别从 `zai`、`alibaba-cn` 补充。
- 先看有没有匹配实际渠道和模型的渠道价；没有才看模型基础价和上下文阶梯。总输入 Token（含缓存读写）严格超过阈值时，整单使用命中的最高阶梯。随后应用时段规则。可在「价格」里指定渠道、时间和用量试算。
- 输入、输出、缓存读和缓存写按每百万 Token 计价。试算的输入总量要包含缓存部分，系统会分开计费。币种换算使用手填汇率，统计统一用美元。扩展可以[提供基础报价](extensions/server.md#业务提供者)，计费用量取自改写前的上游响应。
- **时段**：以请求开始时间选价，流式响应跨时段不会中途换价。按规则的时区计算，含开始、不含结束；跨午夜按开始日匹配星期，排除日期按当地日历日计算。
- **缓存写入**：可为 5 分钟、1 小时分别定价，留空继承当前写入价，填 `0` 表示该时长免费。两个时长的用量都是总写入量的子集，剩余部分按当前写入价计算。
- **批量修改**：只处理当前筛选结果中已选的模型。复制基础价或调整倍率后价格会锁定为手动；套用时段模板会替换时区、排除日期和全部时段。标记免费会清除时段和高级规则。确认时若原价格已变化，需重新预览。

## 读懂日志与数据分析

- **看响应方式**：日志卡片和详情会标注「流式」或「非流式」。两种请求都显示总耗时；只有流式请求显示首字时间和输出速度。
- **看一次请求**：在「日志」展开各次尝试。请求级上游状态码取最后一次实际转发；没有收到 HTTP 响应时留空。HTTP 200 仍可能包含流式错误，结合最终结果和正文判断。查看原始报文及保存期限见[日志与数据保留](deployment.md#日志与数据保留)。
- **看重试**：连续跳过多个 Key 时，日志列表合并刷新，详情和最终记录仍保留每次决策。跳过和熔断不算实际转发。重试恢复率是发生重试后成功的请求数除以发生重试的请求数。
- **看覆盖范围**：日汇总可包含旧数据；按响应方式、推理强度、任务类型、客户端协议或结果筛选时，汇总和趋势只统计已采集的请求明细。鉴权或解析时被拒绝的请求未进入调度，不计入转发分析。删除渠道或密钥不会删除其历史数据。
- **看延迟和缓存**：P50/P95 按请求样本计算，首字延迟只计成功且收到首字的流式请求。缓存读取占比只取缓存读取量和总输入量都已知的配对样本。`—` 表示数据不足，不等于零。小时和分钟峰值按服务器时区的请求开始时间归属。

## 请求不符合预期时

先看响应中的 `message`。下表是网关本地错误；如果日志里已有上游 HTTP 响应，先核对该次尝试使用的供应商、模型和渠道密钥。

| 状态和消息 | 先检查什么 |
| --- | --- |
| 401 `Authentication failed` | 请求是否携带了网关密钥？检查终端变量是否已设置，勿填上游密钥。 |
| 401 `API key is disabled` / `API key has expired` / `API key has reached the max cost` | 在「设置 → API 密钥」分别核对开关、有效期、费用上限和累计用量。 |
| 400 `model not supported` | 网关密钥的可用模型列表中是否包含请求的分组名？ |
| 404 `model not found` | 分组是否存在、拼写是否一致？若扩展改写了入站模型名，检查改写后的值。 |
| 503 `no available channel` | 检查分组是否有成员、成员渠道是否启用，以及路由扩展是否过滤了全部候选。 |

若已有候选但转发失败，检查渠道密钥、[任务类型](#渠道地址怎么填)和「扩展 → 生效范围」。流式响应卡住时，先直连网关排除[反向代理缓冲](deployment.md#反向代理)，必要时短暂开启调试模式查看每次尝试。
