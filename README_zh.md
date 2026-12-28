<div align="center">

<img src="web/public/logo.svg" alt="Octopus Logo" width="120" height="120">

### Octopus

**为个人打造的简单、美观、优雅的 LLM API 聚合与负载均衡服务**

简体中文 | [English](README.md)

</div>

## ✨ 特性

- 🔀 **多渠道聚合** - 支持接入多个 LLM 供应商渠道，统一管理
- 🔑 **多Key支持** - 单渠道支持配置多 Key
- ⚡ **智能优选** - 单渠道多端点，智能选择延迟最小的端点请求
- ⚖️ **负载均衡** - 自动分配请求，确保服务稳定高效
- 🔄 **协议互转** - 支持 OpenAI Chat / OpenAI Responses / Anthropic 三种 API 格式互相转换
- 💰 **价格同步** - 自动更新模型价格
- 🔃 **模型同步** - 自动与渠道同步可用模型列表，省心省力
- 📊 **数据统计** - 全面的请求统计、Token 消耗、费用追踪
- 🎨 **优雅界面** - 简洁美观的 Web 管理面板
- 🗄️ **多数据库支持** - 支持 SQLite、MySQL、PostgreSQL

## 🚀 快速开始

### 🐳 Docker 运行

直接运行

```bash
docker run -d --name octopus -v /path/to/data:/app/data -p 8080:8080 mukmiuikong/octopus:latest
```

或者使用 docker compose 运行

```bash
wget https://raw.githubusercontent.com/MUKAPP/octopus/refs/heads/dev/docker-compose.yaml
docker compose up -d
```

如需在仓库根目录本地构建镜像：

```bash
docker build -t octopus:local .
```

Dockerfile 使用仓库根目录作为构建上下文，并包含当前前端和后端源码。

### 🔄 更新 Docker 镜像

设置页会比对 Docker Hub `latest` 镜像及其相同摘要的 `dev-<短 SHA>` 标签；只有以 `dev-<短 SHA>` 构建的容器才会收到更新提示。

使用 Docker Compose 部署时：

```bash
docker compose pull && docker compose up -d
```

使用 `docker run` 部署时，请拉取镜像后按原 `docker run` 命令重新创建容器，以保留端口、数据卷及其他参数：

```bash
docker pull mukmiuikong/octopus:latest
```

### 🛠️ 源码运行

**环境要求：**

- Go 1.27.5+
- Node.js 20.19+ 或 22.12+
- pnpm

```bash
# 克隆项目
git clone https://github.com/MUKAPP/octopus.git
cd octopus
# 构建前端，产物会直接写入 static/out
cd web && pnpm install && pnpm run build && cd ..
# 启动后端服务
go run main.go start
```

> 💡 **提示**：前端构建产物会被嵌入到 Go 二进制文件中，所以必须先构建前端再启动后端。

**发布产物**

发布脚本会构建二进制工作流所验证的八个平台归档，并准备发布 Docker 镜像所需的 Linux 二进制文件：

```bash
bash scripts/build.sh release
```

归档文件写入 `build/archives/`，Docker 构建输入写入 `build/docker/`。

**开发模式**

```bash
cd web && pnpm install && VITE_PROXY_TARGET="http://127.0.0.1:8080" pnpm run dev
## 新建终端，启动后端服务
go run main.go start
## 访问前端地址
http://localhost:5173
```

### 🔐 默认账户

首次启动后，访问 <http://localhost:8080> 使用以下默认账户登录管理面板：

- **用户名**：`admin`
- **密码**：`admin`

> ⚠️ **安全提示**：请在首次登录后立即修改默认密码。

**忘记密码时重置：**

先正常停止服务并备份数据库，再运行 `octopus passwd --config <配置文件路径> -- <新密码>`。将占位符替换为现有配置路径和新密码，并根据 shell 规则为参数加引号。使用源码时，可用 `go run main.go passwd` 搭配相同参数。

请使用与服务相同的工作目录及 `OCTOPUS_DATABASE_*` 环境变量覆盖：相对数据库路径基于工作目录解析，而不是配置文件所在目录。省略 `--config` 时使用 `data/config.json`；若该文件缺失，正常配置加载流程可能自动创建它。命令会执行正常数据库初始化（包括 schema 迁移），然后将新密码哈希后更新现有用户，无需旧密码；没有现有用户时会报错，不会创建用户。

成功后重新启动服务，因为运行中的服务会在内存中缓存用户密码哈希。密码参数可能进入 shell 历史和进程参数列表，请仅在可信本地环境操作，避免录制命令。`--` 分隔符可用于以连字符开头的密码。

### 📝 配置文件

配置文件默认位于 `data/config.json`，首次启动时自动生成。

**完整配置示例：**

```json
{
  "server": {
    "host": "0.0.0.0",
    "port": 8080
  },
  "database": {
    "type": "sqlite",
    "path": "data/data.db"
  },
  "log": {
    "level": "info"
  }
}
```

**配置项说明：**

| 配置项 | 说明 | 默认值 |
| -------- | ------ | -------- |
| `server.host` | 监听地址 | `0.0.0.0` |
| `server.port` | 服务端口 | `8080` |
| `database.type` | 数据库类型 | `sqlite` |
| `database.path` | 数据库连接地址 | `data/data.db` |
| `log.level` | 日志级别 | `info` |

**数据库配置：**

支持三种数据库：

| 类型 | `database.type` | `database.path` 格式 |
| ------ | ----------------- | --------------------- |
| SQLite | `sqlite` | `data/data.db` |
| MySQL | `mysql` | `user:password@tcp(host:port)/dbname` |
| PostgreSQL | `postgres` | `postgresql://user:password@host:port/dbname?sslmode=disable` |

**MySQL 配置示例：**

```json
{
  "database": {
    "type": "mysql",
    "path": "root:password@tcp(127.0.0.1:3306)/octopus"
  }
}
```

**PostgreSQL 配置示例：**

```json
{
  "database": {
    "type": "postgres",
    "path": "postgresql://user:password@localhost:5432/octopus?sslmode=disable"
  }
}
```

> 💡 **提示**：MySQL 和 PostgreSQL 需要先手动创建数据库，程序会自动创建表结构。

**SQLite 存储说明：**

- 调度后的转发请求结束时，将轻量请求元数据保存到 `request_metadata` 表并长期保留，包括模型与身份快照、协议/任务/流式/推理属性、用量（含上游提供的缓存读写和推理 Token）、成本与耗时、归一化结果类别和 HTTP 状态码，以及结构化渠道尝试元数据。不保存请求/响应正文、图片、请求头、密钥值或自由格式的上游错误正文。元数据随 `include_stats` 统计备份导出导入；清空实时日志或删除渠道/API Key 不删除历史元数据。精细分析从新采集的记录开始，既有日聚合继续保留原有历史范围。

- 转发日志正文保存在内存 store 中，不写入 `config.json` 或数据库。请求正文完整保存，单条无大小上限。已完成记录最多保留 100 条，且全部已保存的请求与响应正文受动态内存预算约束，先达到哪个上限就从最早完成的记录开始淘汰；最新完成的一条和进行中的请求始终保留，即使最新一条本身超过预算也不删除。常规响应正文上限为 256 KiB（262144 字节）：小响应按原字节保存；超限的合法 JSON 响应保存为有损但仍可解析的结构化预览。无论出现在响应中的哪个位置，都会保留 `model`、`id`、`status`、`object`、`usage`、`finish_reason` 等小型排障字段；大型字符串、数组、对象与 base64 字段按有界的单字段上限裁剪，放不下的字段或键会被省略。保存大小、原始大小与被省略的 JSON Pointer 路径通过 `response_content_preview` 报告，不再保留完整响应正文。非 JSON 与非法 UTF-8 响应只保留有效前缀字节。错误信息与单次尝试诊断不做截断。
- 正文预算在请求完成时及每 5 秒重新计算，内存采样最多缓存 1 秒。容量上限为有效总内存的 1/16，最多 512 MiB；已配置的 `GOMEMLIMIT` 也会进一步约束有效总量，但不会由本功能修改。另外预留总内存的 10% 与 64 MiB 中较大者给系统及转发请求，将“当前可用内存 - 预留空间”的四分之一作为压力上限（不足则为 0），最终取两个上限的较小值。Linux 同时读取 `MemAvailable` 和可见 cgroup v1/v2 各级限额及余量，取更紧值；Windows 使用可用物理内存。探测不完整时保守沿用已知限额；完全无法读取总量或不支持的平台回退到 64 MiB 并告警。该预算不是进程 RSS 硬上限，淘汰不会强制 GC，也不保证 RSS 立即下降。
- 每个 SQLite 连接的页缓存上限为 8 MiB（`cache_size(-8192)`），避免多个连接在小内存机器上累积数百 MiB 缓存。若机器内存很小，可额外为进程设置 Go 运行时软上限，例如 `GOMEMLIMIT=300MiB`；它只约束 Go 管理的内存，不是进程或容器的硬上限。
- 普通 `DELETE` 只会产生可复用的空闲页。后台维护每 10 分钟独立执行一次有界 SQLite 增量回收，即使 `relay_logs` 已经为空也会继续回收；每轮最多回收 2048 页（约 8 MiB），不会执行 `VACUUM`。大型存量数据库可能需要较长时间才能完成回收。需要 `auto_vacuum=2`；旧库模式 `0` 由离线紧凑副本流程处理。
- 服务启动时也会回收一次，每轮限时 30 秒且不会重叠执行。每轮使用不等待读者退出的 PASSIVE WAL checkpoint；活跃读事务可能延迟物理文件收缩，且不会强制截断 WAL 文件。MySQL、PostgreSQL 跳过此维护。
- 压缩存量 SQLite 数据库的流程：
  1. 停止服务，然后将 `data.db`、`data.db-wal`、`data.db-shm` 一起备份到其他位置。
  2. 预留紧凑副本、SQLite 开销和安全余量所需的磁盘空间。高度稀疏的数据库所需空间可能远小于原文件，但无法固定保证具体大小。
  3. 运行 `octopus database compact --config <配置文件路径>`。命令会先 checkpoint 源库，再通过 `VACUUM INTO` 写入同目录临时副本，执行 `quick_check`，验证 `auto_vacuum=2` 和 `freelist_count=0`，验证成功后才原子替换原文件。
     验证后的副本在替换前先同步文件；Windows 使用带 `WRITE_THROUGH` 的同卷 `MoveFileEx` 替换，其他平台在重命名后同步父目录。持久化错误会返回给调用方。
  4. 确认成功后，再启动新版本并等待建索引完成。
- 不要在容器运行期间对绑定卷执行 `database compact`。

**环境变量：**

所有配置项均可通过环境变量覆盖，格式为 `OCTOPUS_` + 配置路径（用 `_` 连接）：

| 环境变量 | 对应配置项 |
| ---------- | ----------- |
| `OCTOPUS_SERVER_PORT` | `server.port` |
| `OCTOPUS_SERVER_HOST` | `server.host` |
| `OCTOPUS_DATABASE_TYPE` | `database.type` |
| `OCTOPUS_DATABASE_PATH` | `database.path` |
| `OCTOPUS_LOG_LEVEL` | `log.level` |
| `OCTOPUS_RELAY_MAX_SSE_EVENT_SIZE` | 最大 SSE 事件大小(可选) |
| `OCTOPUS_IMAGES_BODY_MEMORY_THRESHOLD_MB` | Images 请求体内存缓存阈值，超过阈值会落盘临时文件(可选，默认 16) |
| `OCTOPUS_IMAGES_BODY_MAX_MB` | Images 请求体最大大小限制，超过限制将拒绝请求(可选，默认 256) |
| `OCTOPUS_IMAGES_BODY_TMP_DIR` | Images 请求体临时文件目录(可选，默认 `./cache`) |
| `OCTOPUS_IMAGES_BODY_TMP_CLEANUP_HOURS` | 启动时清理临时文件的时间阈值(可选，默认 24) |

## 📸 界面预览

### 🖥️ 桌面端

<div align="center">
<table>
<tr>
<td align="center"><b>首页</b></td>
<td align="center"><b>渠道</b></td>
<td align="center"><b>分组</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-home.png" alt="首页" width="400"></td>
<td><img src="web/public/screenshot/desktop-channel.png" alt="渠道" width="400"></td>
<td><img src="web/public/screenshot/desktop-group.png" alt="分组" width="400"></td>
</tr>
<tr>
<td align="center"><b>价格</b></td>
<td align="center"><b>日志</b></td>
<td align="center"><b>设置</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-price.png" alt="价格" width="400"></td>
<td><img src="web/public/screenshot/desktop-log.png" alt="日志" width="400"></td>
<td><img src="web/public/screenshot/desktop-setting.png" alt="设置" width="400"></td>
</tr>
</table>
</div>

### 📱 移动端

<div align="center">
<table>
<tr>
<td align="center"><b>首页</b></td>
<td align="center"><b>渠道</b></td>
<td align="center"><b>分组</b></td>
<td align="center"><b>价格</b></td>
<td align="center"><b>日志</b></td>
<td align="center"><b>设置</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/mobile-home.png" alt="移动端首页" width="140"></td>
<td><img src="web/public/screenshot/mobile-channel.png" alt="移动端渠道" width="140"></td>
<td><img src="web/public/screenshot/mobile-group.png" alt="移动端分组" width="140"></td>
<td><img src="web/public/screenshot/mobile-price.png" alt="移动端价格" width="140"></td>
<td><img src="web/public/screenshot/mobile-log.png" alt="移动端日志" width="140"></td>
<td><img src="web/public/screenshot/mobile-setting.png" alt="移动端设置" width="140"></td>
</tr>
</table>
</div>

## 📖 功能说明

### 📡 渠道管理

渠道是连接 LLM 供应商的基础配置单元。

**扩展路由：** `defer_candidate` 默认延后当前 Key，指定 `scope: "channel"` 时延后该渠道的所有剩余候选。第二轮忽略软延后，仍执行硬跳过、请求拒绝和配额检查。渠道级硬跳过优先于 Key 级硬跳过。

**Key 选择与恢复：** 渠道沿用分组调度顺序；渠道内优先按累计费用从低到高尝试已启用、非空且不在 429 五分钟冷却期内的 Key，可重试错误会继续尝试其他 Key 或渠道。正常候选耗尽后，第二轮允许重新尝试此前因冷却或熔断跳过的项，无须等待冷却到期；只有一个 Key 的渠道也能在下一次请求中重新尝试。如果首轮未能开始任何真实尝试，且全部延后候选都因熔断被拦截，则将这些「渠道 / Key / 上游模型」组合的熔断器全部重置为正常放行，包括已有半开探针占用的项；即使其他请求立即再次熔断或占用探针，本请求的第二轮仍获准转发。恢复仅作用于这些组合，不启用禁用 Key。混合 429 冷却场景或首轮已有真实尝试时，沿用原有单探针规则。同一请求对每个组合最多真实转发一次。普通探测失败保留熔断退避历史，成功或全熔断恢复时清零；响应已结束时不再重试。

**流式上游错误：** 上游以 HTTP 2xx 返回普通 JSON 错误对象时，即使标为 SSE，也会在流解码前捕获完整且不超过 1 MiB 的错误正文，并沿既有错误链返回具体原因、记录真实 HTTP 状态，避免被空响应错误覆盖。正常 SSE 仍按原流读取；取消、超时和传输错误保留原语义。

客户端错误和实时日志会移除可识别的网关请求转储和堆栈。错误消息字段、每次尝试的诊断和最终日志错误各限 4096 字节，超长文本在 UTF-8 字符边界截断并标记 `[truncated]`。超长错误按客户端协议重新编码。调试模式的原始报文仍按独立上限保存，可能包含敏感信息。

**调试日志：** 在设置 → 日志设置中开启「调试模式」（默认关闭），新请求会按渠道尝试保存原始上游请求与响应正文。日志详情的「原始报文」可查看各次尝试，包括失败尝试和原始 SSE。请求正文完整保存，每次尝试的原始响应最多保存前 8 MiB（8388608 字节），超限时明确提示下载仅包含已保存前缀。采集完整性仅表示是否观察到 HTTP 响应体的 EOF；请求成功但未确认 EOF 时显示中性说明，不据此断言响应缺失。常规视图与原始报文的文本预览均最多显示 20,000 个 Unicode 字符，复制和下载使用完整的已保存正文，不受页面预览限制；所有尝试正文共用现有日志内存预算、100 条完成记录限制与清理规则，仅保存在内存中。关闭开关影响后续新请求，已有调试正文随日志清理。

**Responses 流式兼容：** 工具调用完成时始终携带 JSON 参数字符串，无参数调用以 `"{}"` 收尾；reasoning 条目在条目完成事件与最终响应快照中同步标记为完成。AnyRouter 的 Gemini `*-cc-format` 工具调用从 Responses `reasoning.encrypted_content` 回传历史时，保留原始 thinking 文本及签名，确保工具结果带回所需的推理上下文。

**Base URL 说明：**

程序会根据渠道类型自动补全 API 路径，您只需填写基础 URL 即可：

| 渠道类型 | 自动补全路径 | 填写 URL | 完整请求地址示例 |
| ---------- | ------------- | ---------- | ----------------- |
| OpenAI Chat | `/chat/completions` | `https://api.openai.com/v1` | `https://api.openai.com/v1/chat/completions` |
| OpenAI Responses | `/responses` | `https://api.openai.com/v1` | `https://api.openai.com/v1/responses` |
| OpenAI Images | `/images/generations`、`/images/edits`、`/images/variations` | `https://api.openai.com/v1` | `https://api.openai.com/v1/images/generations` |
| Anthropic | `/messages` | `https://api.anthropic.com/v1` | `https://api.anthropic.com/v1/messages` |
| Gemini | `/models/:model:generateContent` | `https://generativelanguage.googleapis.com/v1beta` | `https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent` |
| AnyRouter | 按上游模型名自动路由（`*-cc-format` / `claude-*` → `/v1/messages`，`gemini-*` → `/v1beta/models/:model:generateContent`，其余 → `/v1/responses`；拉取模型统一走 `/v1/models`） | `https://anyrouter.top` | `https://anyrouter.top/v1/responses`、`https://anyrouter.top/v1/messages`、`https://anyrouter.top/v1beta/models/gemini-4-neon:generateContent` |

> 💡 **提示**：填写 Base URL 时无需包含具体的 API 端点路径，程序会自动处理。

---

### 📁 分组管理

分组用于将多个渠道聚合为一个统一的对外模型名称。

**核心概念：**

- **分组名称** 即程序对外暴露的模型名称
- 调用 API 时，将请求中的 `model` 参数设置为分组名称即可

**负载均衡模式：**

| 模式 | 说明 |
| ------ | ------ |
| 🔄 **轮询** | 每次请求依次切换到下一个渠道 |
| 🎲 **随机** | 每次请求随机选择一个可用渠道 |
| 🛡️ **故障转移** | 优先使用高优先级渠道，仅当其故障时才切换到低优先级渠道 |
| ⚖️ **加权分配** | 根据渠道设置的权重比例分配请求 |
| 💸 **倍率优先** | 按渠道倍率从低到高选择；倍率相同时优先使用渠道优先级数值较小的渠道 |

渠道倍率和优先级可在渠道设置中配置。渠道优先级默认为 `0`，仅在倍率优先模式下倍率相同时参与排序；数值越小越优先。渠道开启自动同步后，如果上游是 Sub2API，程序会同时获取该 API Key 当前生效的倍率；获取失败时保留原倍率。渠道列表会在自动同步成功获取的倍率胶囊内显示同步标志；手动修改倍率后，该标志会清除。

编辑渠道的倍率最低可设为 `0`，也可使用正数，负数不允许。倍率优先模式下 `0` 排在正倍率之前，分组、日志与备份导入/导出均保留 `0`；创建渠道仍默认为 `1`。倍率用于选路并记录到日志，费用按实际转发模型的有效报价计算，设为 `0` 不表示使用费用清零。

> 💡 **示例**：创建分组名称为 `gpt-4o`，将多个供应商的 GPT-4o 渠道加入该分组，即可通过统一的 `model: gpt-4o` 访问所有渠道。

---

### 💰 价格管理

管理系统中的模型价格信息。

**数据来源：**

- 系统会定期从 [models.dev](https://github.com/sst/models.dev) 同步更新模型价格数据
- 当创建渠道时，若渠道包含的模型不在 models.dev 中，系统会自动在此页面创建该模型的价格信息,所以此页面显示的是没有从上游获取到价格的模型，用户可以手动设置价格
- 也支持手动创建 models.dev 中已存在的模型，用于自定义价格

**价格优先级：**

| 优先级 | 来源 | 说明 |
|:------:|------|------|
| 🥇 高 | 本页面 | 用户在价格管理页面设置的价格 |
| 🥈 低 | models.dev | 自动同步的默认价格 |

**扩展报价与结算：** 请求开始时固定 `model.price_quote` 扩展版本和配置，热重载只影响新请求。扩展可覆盖 `input`、`output`、`cacheRead`、`cacheWrite` 基础单价。省略的单价继承默认值，渠道、阶梯和时段规则仍然适用。没有默认价（包括未定价占位记录）时，`ctx.defaultFound` 为 `false`，须同时提供输入和输出单价，省略的缓存单价为零。显式 `0` 有效；未提供任何单价或任一单价不是有限非负数时，整份报价回退到默认价。

计费和统计使用改写前的原始上游用量。流式响应按字段合并同一次尝试的累计值，不累加重复帧。响应补丁不能修改 `usage`、`response.usage`、`message.usage` 或 `usageMetadata`。

流式扩展改写共享每事件 25 ms 的执行截止时间，每次上游尝试累计处理预算为 250 ms。单事件超过 64 KiB，或已处理流数据超过 8 MiB 时，原样透传；非法、冲突或超预算的本次改写会被忽略，保留此前合法的改写。协议 ID、模型、用量、错误和终止字段均受保护，通过替换父对象也不能绕过。终态帧只读，choice/block 的结束帧不会阻止继续读取后续用量帧。

流式 `observe` 绑定异步读取改写前的上游事件副本。每次尝试只有一个消费者，队列最多 32 个事件（排队事件数据最多 2 MiB），每次订阅执行截止时间为 25 ms，所有订阅共享累计 250 ms 的处理预算。队列满、大小或预算超限、流关闭时丢弃观测，不等待订阅完成，也不影响转发、计费和配额结算。`stream_summary` 审计提供 `stream_enqueued`、`stream_processed`、`stream_dropped`、`stream_budget_exceeded`，这些是整条流的观测计数，不用于计费。取消会关闭队列并打断正在执行的订阅。

`onError` 独立提供 `responseCommitted` 与 `retryable`：仅提交响应头或心跳仍可回退；已写响应内容、真实终态、客户端写失败或请求取消后禁止重试。`retry` 决策只提供建议，仍由宿主原有调度器决定，不能重放已提交内容或绕过配额结算。

> 💡 **提示**：如需覆盖某个模型的默认价格，只需在价格管理页面为其设置自定义价格即可。

---

### 🧩 扩展安装与绑定

- 清单中的 `priority` 默认为 `100`，数值越小越先执行，显式设置的 `0` 有效。
- 业务提供者的 `scope` 支持 `global`（省略时默认）、`channel.validate` 的 `channel:<正整数 ID>` 和 `model.price_quote` 的 `model:<名称>`（归一化为小写），拒绝其他维度。渠道创建尚无 ID，仅使用全局校验；更新传入已有 ID。不重叠的作用域可共存；未仲裁的重叠提供者不能原子激活，旧数据库已有冲突在重叠范围回退内置实现。
- 扩展中心“业务提供者”可选择已安装扩展、内置实现或无冲突的自动解析。`PUT /api/v1/extensions/providers/:point` 接收 `extension_id`（扩展 ID、`builtin:<point>` 内置提供者 ID 或空字符串恢复自动）与独立的 `expected_revision`（初始为 `0`，由 `GET /api/v1/extensions/providers` 返回）。选择仅影响该实现声明的作用域；选中扩展被停用、缺失或不兼容时回退内置，不改选其他扩展。选择单独持久化，不随配置导入导出授权。
- 停用模型同步时，服务端扩展声明 `providers: [{point: core.model.sync, operation: disable, scope: global}]`，不声明 provider 函数；该扩展点仅支持全局停用。手动 `/api/v1/channel/sync` 与后台 `sync_llm_interval` 在联网、倍率/模型写入及清理前检查同一闸门。停用期间手动入口返回 HTTP 409，后台保留间隔但跳过业务；停用/卸载扩展或选择内置实现后，后续调用恢复同步，已开始的工作沿用开始时的决定。
- 配置按包默认值、实例配置、单条绑定覆盖逐层替换顶层字段。每条绑定独立校验；修改实例、安装或回滚时也会复核已有绑定（含停用项）。`configSchema.additionalProperties: false` 可拒绝未声明字段。
- 在 `configSchema` 下用 `constraints: [{left: lower, op: "<", right: upper}]` 声明数值比较。两端须是 `properties` 中不同的 `integer` 或 `number` 字段，支持 `<`、`<=`、`>`、`>=`。缺少可选字段时跳过比较；必填项另列入 `required`。
- 管理写入在 JSON 中传 `expected_revision`（DELETE 用同名查询参数）。安装新实例传 `0`；覆盖安装、启停、配置、权限、回滚、卸载、界面授权或撤销传 `extension.revision`，成功后实例修订递增。新建绑定也校验所属实例修订（无实例的纯配额绑定传 `0`），修改或删除绑定传绑定自身的 `revision`。不要使用列表顶层的快照修订。冲突返回 HTTP 409，刷新后再确认变更。
- 安装与回滚先校验候选包、配置和绑定，编译后在隔离沙箱执行声明的 Hook 冒烟请求，再在事务内准备快照；准备或提交失败保留原活动版本。安装可传 `trial_runs`（最多 32 个，格式同离线试运行请求）替代默认冒烟请求，以候选实例配置和权限执行，也可提供 `config_override` 验证绑定配置。发布试运行共享本次准备内初始为空的内存 KV，保留已授权的读写接口；历史离线试运行仍只读。试运行不联网、不扣额、不写生产 KV 或审计；任务、provider 和 action 的导出契约在编译时检查，provider/action 业务输入仍需单独验收。
- 发布历史的 `config_json` 和 `granted_permissions_json` 保留首次安装快照，`effective_config_json` 和 `effective_granted_permissions_json` 保存离开该版本前的状态。回滚优先恢复最后生效配置；当前版本回滚不改配置。回滚授权取当前授权与目标申请集合的交集，不恢复已撤权限、界面信任、已耗额度或私有 KV。只回收不被当前快照引用的编译缓存，在途请求继续使用旧快照；历史磁盘包保留供回滚。
- 多实例须共享同一数据库，并由部署方向各实例分发相同版本与摘要的包。管理写入在同一事务推进共享快照修订；后台每 5 秒跟进，已开始的请求保留旧快照。缺包实例切换到该修订的不可用状态，匹配的 `required` / `enforce` 绑定按 `on_mismatch` 阻断，不继续使用旧包；补齐包后自动重试加载。同修订重载不重复注册任务，准备或提交失败保留原快照。
- `tasks` 每项可声明 `executionMode: single_instance`（默认）或 `per_instance`，并继续使用 `intervalSeconds`、`timeoutMs`、`runOnStart`。单实例模式使用数据库时钟与跨版本共享租约，同一任务在一个间隔内至多准入一次；完成后保留下一次时间，实例退出后租约自动到期。它不保证崩溃后的业务恰好一次或补跑。逐实例模式每个实例执行，但仍检查共享修订并防止本机重入。热更新、权限撤销、停用、卸载和管理器关闭会回收调度，已排队的旧回调失效；配置导入同步到其它实例时也不触发 `runOnStart`。
- SQLite 遇到短暂锁竞争时，任务准入和租约释放会有限次重试。每次准入重试都通过新事务重新检查共享修订和租约，不重复执行任务钩子。
- 有私有状态格式的包可声明 `stateSchemaVersion`；切换到不同格式且已有 KV 时，目标清单须在 `compatibleStateVersions` 中列出当前格式（空字符串表示旧包未声明或重装后的未知格式）。宿主不运行包内迁移。配套界面可用 `ui.client.serverVersions: ">=1.0.0 <2.0.0"` 声明后端语义版本范围；不匹配时不下发界面贡献或资产，原因在界面清单的 `unavailable` 中返回，独立授权记录保持不变。单文件限制 8 MiB，整包限制 64 MiB；摘要、编译和资产响应使用同一次扫描的字节。
- `POST /api/v1/extensions/bindings` 默认启用新绑定。传入 `enabled: false` 可创建禁用的绑定，即使设置了 `required: true` 也不会生效。
- 渠道概览也会按 `match_json.channel_ids` 筛选全局绑定。渠道绑定的范围还包含其 `scope_id` 指定的渠道。其他条件在实际请求中匹配。
- 仅已安装的扩展可以获得界面授权，授权独立于后端启用开关。卸载会撤销所有界面的授权并保留发布历史。重装相同 ID 和版本时须使用原包，界面需要重新授权；如果包内容有变，请发布新版本。
- 管理端在授权或配置变更后同步扩展界面，也可在扩展中心点击“刷新”手动同步。刷新失败时保留本次登录最近一次成功获取的清单。隔离页使用 `isolated:<扩展 ID>` 路由，支持原地更新。同页模块（`trusted-page`）开始加载后，模块集合、生效配置或授权能力变化时，页面会提示管理员重载以应用变更。访问 `?safe-ui=1` 可跳过扩展界面并管理授权。
- 在 `setup` 阶段，凡是 `ctx.ui.has(id)` 返回真的目标，均可通过 `ctx.ui.original(id)` 获取未经改写的 React 组件。原本懒加载的页面和卡片仍按需加载。
- `ctx.ui.add` 的 `before` 和 `after` 引用同一插槽内的贡献项 ID。满足前置条件的项按 `order`（默认 `100`）、扩展优先级、ID 依次升序排列。缺失的引用会被忽略；出现循环依赖时，宿主拒绝本次扩展的整批界面贡献。

---

### ⚙️ 设置

系统全局配置项。

**API 密钥并发上限：**

在设置页创建或编辑 API 密钥时配置“并发上限”。`max_concurrency` 接受非负整数；`0`、表单留空或省略字段均表示不限。既有密钥与旧备份自动默认为 `0`，无需回填。

上限按密钥 ID、单个 Octopus 进程计算，所有转发接口与模型共用，不是多副本的集群总上限。超限请求在原 HTTP 连接中按 FIFO 等待，不返回 429，也没有额外排队超时；客户端取消及既有连接、反向代理超时仍然生效。流式请求直到流结束才释放名额，重试仍占同一个名额。密钥 login/stats 与 `/v1/models` 不排队。

配置立即生效：提高上限或改为 `0` 会放行等待者，降低上限不取消已准入请求。禁用、删除密钥或将有效期改到过去，会使等待者收到 401；自然过期在唤醒时检查，模型权限也会在转发前重新检查。

**统计保存周期（分钟）：**

由于程序涉及大量统计项目，若每次请求都直接写入数据库会影响读写性能。因此程序采用以下策略：

- 统计数据先保存在 **内存** 中
- 按设定的周期 **定期批量写入** 数据库

> ⚠️ **重要提示**：退出程序时，请使用正常的关闭方式（如 `Ctrl+C` 或发送 `SIGTERM` 信号），以确保内存中的统计数据能正确写入数据库。**请勿使用 `kill -9` 等强制终止方式**，否则可能导致统计数据丢失。

## 🔌 客户端接入

### OpenAI SDK

```python
from openai import OpenAI
import os

client = OpenAI(   
    base_url="http://127.0.0.1:8080/v1",   
    api_key="sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg", 
)
completion = client.chat.completions.create(
    model="octopus-openai",  // 填写正确的分组名称
    messages = [
        {"role": "user", "content": "Hello"},
    ],
)
print(completion.choices[0].message.content)
```

### Claude Code

编辑 `~/.claude/settings.json`

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:8080",
    "ANTHROPIC_AUTH_TOKEN": "sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg",
    "API_TIMEOUT_MS": "3000000",
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
    "ANTHROPIC_MODEL": "octopus-sonnet-4-5",
    "ANTHROPIC_SMALL_FAST_MODEL": "octopus-haiku-4-5",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "octopus-sonnet-4-5",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "octopus-sonnet-4-5",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "octopus-haiku-4-5"
  }
}
```

### Codex

编辑 `~/.codex/config.toml`

```toml
model = "octopus-codex" # 填写正确的分组名称

model_provider = "octopus"

[model_providers.octopus]
name = "octopus"
base_url = "http://127.0.0.1:8080/v1"
```

编辑 `~/.codex/auth.json`

```json
{
  "OPENAI_API_KEY": "sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg"
}
```

---

## 🤝 致谢

- 🙏 [looplj/axonhub](https://github.com/looplj/axonhub) - 本项目的 LLM API 适配模块直接源自该仓库的实现
- 📊 [sst/models.dev](https://github.com/sst/models.dev) - AI 模型数据库，提供模型价格数据
- 🇨🇳 [AtomGit](https://atomgit.com/bestruirui/octopus) - 国内代码托管
