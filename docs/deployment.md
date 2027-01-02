# 部署、配置与维护

[快速开始](../README_zh.md) · [客户端接入](usage.md) · [扩展开发](extensions/README.md)

[源码运行](#从源码运行) · [数据库](#配置文件与数据库) · [反向代理](#反向代理) · [升级与回退](#升级与备份) · [重置密码](#忘记管理员密码) · [容器维护](#容器内执行维护命令) · [日志保留](#日志与数据保留)

## 选择启动方式

| 方式 | 启动命令 | 默认访问地址 | 持久化位置 |
| --- | --- | --- | --- |
| 仓库 [Compose](../docker-compose.yaml) | 在仓库根目录运行 `docker compose up -d` | <http://127.0.0.1:20001> | 宿主机 `./data` 挂载到 `/app/data` |
| 已解压的二进制 | 在可写目录运行 `./octopus start` | <http://127.0.0.1:8080> | 工作目录下的 `data/` |
| 源码 | 构建前端后执行 `go run main.go start` | <http://127.0.0.1:8080> | 工作目录下的 `data/` |

直接启动服务默认监听 `0.0.0.0`。新库初始用户名和密码均为 `admin`，对外开放前先改密码并配置 HTTPS。容器内保持监听 `0.0.0.0`，在宿主机限制端口映射。

**二进制安装**：从[滚动发布页](https://github.com/MUKAPP/octopus/releases/tag/octopus-binaries)选择系统和架构对应的 ZIP。`darwin` 代表 macOS，Apple 芯片选 `arm64`，常见 Intel/AMD 64 位机器选 `x86_64`。解压到可写目录，在该目录打开终端。仅供本机使用时：

- Linux / macOS：`OCTOPUS_SERVER_HOST=127.0.0.1 ./octopus start`。若解压时丢失执行位，先运行 `chmod +x ./octopus`。
- Windows PowerShell：`$env:OCTOPUS_SERVER_HOST = '127.0.0.1'; .\octopus.exe start`。

打开 <http://127.0.0.1:8080>。重启时沿用相同工作目录和环境变量，避免误用新数据库。发布页会替换旧文件，升级前保留可用版本的压缩包。

### 从源码运行

准备 Go 1.27.5 或更高版本、Node.js 22.12+ 和 pnpm。在仓库根目录执行：

```bash
(cd web && pnpm install --frozen-lockfile && pnpm build)
go run main.go start
```

前端构建会先做 TypeScript 检查，再清空并重建 `static/out/`。Go 编译时嵌入该目录；更新内嵌界面后需重新编译并启动后端。只开发前端时，另开终端在 `web/` 下执行 `pnpm dev`，访问 Vite 输出的地址（通常是 `http://localhost:5173`）。只有 `/api` 会代理到 `http://127.0.0.1:8080`，可用 `VITE_PROXY_TARGET` 改写。测试扩展管理写入时使用后端直接提供的页面，避免开发代理改写 Host 导致同源校验失败。

- 后端检查：仓库根目录 `go test ./...`。前端检查：在 `web/` 运行 `pnpm lint` 和 `pnpm build`。参见 [Web 开发说明](../web/README.md) 和[贡献指南](../CONTRIBUTING.md)。
- 本地镜像：在仓库根目录运行 `docker build -t octopus:local .`。默认 Compose 使用发布镜像，不会自动改用本地标签。
- 发布归档：见下方[构建发布包](#构建发布包)。日常开发只需前面的源码启动命令。

### 构建发布包

在仓库根目录运行 `bash scripts/build.sh release`。除 Go、Node.js 和 pnpm 外，需 Bash、Git、`python3`、`curl`、`unzip`、`tar`、`zip` 和 `md5sum`（macOS 可用 `md5`）。脚本会：

1. 执行 `go mod tidy` 和 `pnpm install`，可能改动依赖文件；重新构建内嵌前端。
2. 通过 [updatePrice.py](../scripts/updatePrice.py) 联网读取 [models.dev](https://models.dev/api.json)，将有效报价合并到受版本控制的 `internal/price/presets.go`，并用 `gofmt` 格式化。上游下架或缺少输入、输出单价的型号保留原有预设，避免误用其他型号的价格。请先保存本地改动。
3. 交叉编译并将二进制及校验清单写入 `build/bin/`，ZIP 写入 `build/archives/`，镜像输入写入 `build/docker/`。`md5.txt` 对应未压缩的二进制，不是 ZIP。包内附[双语启动说明](binary.md)和许可证；CI 打包时将在线指南链接指向本次构建的提交。

[二进制工作流](../.github/workflows/binaries.yml)还会先解析 AxonHub 的 `unstable` 版本；同一提交的本地构建与 CI 可能使用不同依赖。

## 配置文件与数据库

首次默认启动会生成 `data/config.json`。使用现有文件可执行 `./octopus start --config /path/to/config.json`。修改文件或环境变量后重启生效。

```json
{
  "server": { "host": "0.0.0.0", "port": 8080 },
  "database": { "type": "sqlite", "path": "data/data.db" },
  "log": { "level": "info" },
  "extensions": { "audit_retention_days": 30 }
}
```

环境变量覆盖文件值：在配置项前加 `OCTOPUS_`，转为大写，用下划线替换点，例如 `OCTOPUS_SERVER_PORT`、`OCTOPUS_DATABASE_TYPE`、`OCTOPUS_DATABASE_PATH` 和 `OCTOPUS_LOG_LEVEL`。容器内部端口改动后，端口映射的右侧也要改。

| `database.type` | `database.path` |
| --- | --- |
| `sqlite` | 文件路径，默认 `data/data.db`，相对路径按**进程工作目录**解析 |
| `mysql` | MySQL DSN，格式为 `用户名:密码@tcp(主机:3306)/库名` |
| `postgres` | PostgreSQL 连接串，如 `host=db port=5432 user=octopus dbname=octopus sslmode=require`，按部署环境配置认证 |

使用外部数据库时先创建数据库并授予建表、迁移所需权限。启动会初始化或迁移表结构；修改连接地址不会搬迁已有数据。备份和配置可能含有上游凭据，请限制访问。

**扩展目录**与**日志图片缓存**分别位于配置文件旁的 `extensions/` 和 `log-images/`，与相对数据库路径的规则不同。用 `start --extensions-dir <目录>` 可另指定扩展根目录。会话分析相关的 `extensions.client_profile` 配置见[服务端扩展](extensions/server.md#会话与配额)。

### Compose 连接已有的外部数据库

在仓库根目录的 `docker-compose.yaml` 旁新建 `compose.db.yaml`，把下面的环境变量合并到现有服务。数据库需已创建，且能从容器内访问。示例使用 PostgreSQL：

```yaml
services:
  octopus:
    environment:
      OCTOPUS_DATABASE_TYPE: postgres
      OCTOPUS_DATABASE_PATH: "${OCTOPUS_DB_DSN:?Set OCTOPUS_DB_DSN}"
```

通过部署环境注入 `OCTOPUS_DB_DSN`，格式见上表；这里的变量名只供 Compose 替换。MySQL 改用 `mysql` 和对应 DSN。不要把真实连接串提交到仓库。先校验，再启动；第二条命令可能重建容器并初始化或迁移目标库：

```bash
docker compose -f docker-compose.yaml -f compose.db.yaml config -q
docker compose -f docker-compose.yaml -f compose.db.yaml up -d
```

**后续维护也要带上这两个 `-f` 参数并使用相同环境**，否则可能连回默认 SQLite。外部库需要单独备份，复制 `./data` 不会备份它。

## 反向代理

部署在 `/octopus/` 这样的子目录时，将缺少末尾斜杠的入口重定向到带斜杠的地址，转发时去掉目录前缀。保留查询参数、请求体、外部 Host（含非默认端口）、Origin、认证头和 Cookie；扩展管理写入会比较来源和 Host。禁用 API 缓存与 SSE 缓冲，并为流式请求留足超时时间。此时客户端使用 `https://网关域名/octopus/v1`。

以下配置适用于在宿主机终止 HTTPS 的 Nginx，后端使用仓库 Compose 的本机端口。把两个 `location` 放进已有的 HTTPS `server`，按需调整请求大小和两次上游读取之间的超时：

```nginx
location = /octopus {
    return 308 /octopus/$is_args$args;
}

location /octopus/ {
    proxy_pass http://127.0.0.1:20001/;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_cache off;
    proxy_read_timeout 300s;
    client_max_body_size 32m;
}
```

`proxy_pass` 末尾的 `/` 用于去掉前缀。以 `nginx -t` 检查配置，通过后按现有流程重载。访问 `/octopus/`，再用网关密钥请求 `/octopus/v1/models`，最后用一次流式请求验证输出能逐步到达。若部署在根路径，只保留第二段并改成 `location /`。

同一来源的不同子目录共享登录 Cookie 和本地存储。需要隔离管理身份时请使用不同域名。详见[子目录与 PWA](../web/README.md#反向代理子目录与-pwa)。

## 升级与备份

**选择版本。** [镜像发布工作流](../.github/workflows/dockerhub.yml)在 `dev` 分支构建时发布 `latest`、`dev` 和 `dev-<短提交号>` 等标签。需要固定版本时，在 Compose 的 `image` 或 `docker run` 中使用 `mukmiuikong/octopus@sha256:<实际摘要>`。可用 `docker image inspect mukmiuikong/octopus:latest --format '{{json .RepoDigests}}'` 查看本地已拉取镜像的完整引用。升级前记录当前运行的镜像版本，保留旧镜像；不要假定本机的 `latest` 仍指向运行中的版本。

**备份。** 正常停服并备份配置、数据库及扩展包。SQLite 需一起备份仍存在的 `-wal`、`-shm` 文件。内存统计按设置的周期写入数据库，正常退出可刷新缓存；使用 `Ctrl+C`、`SIGTERM` 或 `docker compose stop`，不要强制终止进程。

- Compose：固定版本时先更新镜像引用，再在原目录执行 `docker compose pull && docker compose up -d`。
- `docker run`：先确认数据在容器外，拉取目标版本（固定摘要或选定的标签）。停止并移除旧容器后，沿用原数据挂载、端口和环境变量重建容器。
- 二进制：停止旧进程，替换程序后从原工作目录启动，保留配置参数和环境变量。

**验收与回退。** 检查启动日志和管理登录，核对原有分组，再[列出模型并实际转发](usage.md#先分清两个地址和两把密钥)。如需回退，停止所有写入，单独保存升级后的现场，再恢复旧镜像或二进制及配套的升级前数据库、配置和扩展包。启动可能已迁移表结构，不能只换回程序。恢复旧备份会丢失备份后的写入。

统计备份勾选 `include_stats` 会包含请求元数据。扩展中心的配置导出不含包文件和授权，迁移时还需要[分发包并检查授权](extensions/README.md#升级回滚与迁移)。

### 忘记管理员密码

停止服务并备份数据库。用与服务相同的工作目录、配置文件和 `OCTOPUS_DATABASE_*` 环境变量运行以下命令，替换示例参数：

```bash
./octopus passwd --config data/config.json -- '替换为新密码'
```

源码运行时用 `go run main.go passwd` 替代 `./octopus passwd`。命令会初始化数据库、执行迁移并替换现有用户的密码哈希，不会新建用户。密码参数可能出现在进程列表和 shell 历史中，请在可信终端操作。成功后重启服务。

### 回收 SQLite 空间

删除记录后空闲页可复用，数据库文件不一定立即变小。`auto_vacuum=2` 时，启动和此后每 10 分钟最多回收 2048 页，并执行 PASSIVE WAL checkpoint。活跃读事务可能推迟收缩。

旧库为 `auto_vacuum=0` 或需离线压缩时：

1. 停止所有读写该库的进程和容器，备份数据库以及同目录中存在的 `-wal`、`-shm` 文件。预留足够空间存放紧凑副本。
2. 在原工作目录按原配置执行 `./octopus database compact --config data/config.json`。它会 checkpoint 源库，使用 `VACUUM INTO` 创建同目录副本，通过 `quick_check`、增量回收模式与空闲页检查后再替换原库。
3. 确认成功后重启。此命令只适用于 SQLite。

### 容器内执行维护命令

以下命令适用于仓库默认 Compose、默认配置和挂载。先停止所有访问该库的实例并备份，再**任选一项**维护操作。`run --rm` 创建一次性容器，复用服务的数据挂载。

```bash
docker compose stop octopus
```

确认备份完成后，重置密码（Bash；输入不会写入命令历史，但运行期间仍是进程参数）：

```bash
read -rsp '新密码: ' new_password && echo
docker compose run --rm --no-deps octopus /app/octopus passwd --config /app/data/config.json -- "$new_password"
unset new_password
```

或仅对 SQLite 执行离线压缩：

```bash
docker compose run --rm --no-deps octopus /app/octopus database compact --config /app/data/config.json
```

确认命令成功后再执行 `docker compose up -d octopus`。如果原本用 `docker run`，改用 `docker run --rm` 加原镜像、数据挂载、数据库环境变量和网络，镜像名后接相同的 `/app/octopus ...` 子命令。维护命令会替换镜像默认启动脚本；若配置了 `PUID` / `PGID`，通过 `--user UID:GID` 显式沿用数据目录的属主。

## 日志与数据保留

| 数据 | 保存方式 | 清理方式 |
| --- | --- | --- |
| 实时请求、响应与尝试 | 进程内存；最多 100 条已完成记录，受正文预算限制 | 清空、淘汰或重启后失去正文 |
| 生成图片的本地预览 | `log-images/`，独立总预算 512 MiB | 随日志释放，重启时清理；远程图片只保留 URL |
| 用量、耗时、结果、成本与结构化尝试 | 数据库的 `request_metadata`，不含请求或响应正文 | 长期保留；清空实时日志不会清除分析历史 |
| 扩展审计 | 数据库，默认保留 30 天 | 启动时及每 24 小时清理，`OCTOPUS_EXTENSIONS_AUDIT_RETENTION_DAYS` 可设 1～3650 |

请求正文完整保存；常规响应最多保存 256 KiB。超限 JSON 保存可解析的有损预览，非 JSON 保留有效前缀。页面文本预览最多显示 20,000 个字符，复制和下载只能取得**实际保存的部分**。错误摘要另限 4096 字节。

常规流式日志保存聚合后的响应，不保存逐帧历史。Anthropic Messages 的工具参数超限时，日志会裁剪长字符串和容器条目，按实际保留的字节数扣减共享预算。若预算耗尽，收到的参数完全无法保留，日志会省略对应的 `input` 并记录裁剪，不会以 `{}` 代替。裁剪明细最多展示 32 条，其余计入 `omitted_details`。

若生成中断导致参数不是完整 JSON（例如 `stop_reason` 为 `max_tokens`），日志会把保留的片段作为 `input` 字符串保存；参数不完整本身不会触发超限提示。

若聚合时已因容量限制省略整块内容或裁剪工具参数，预览中的原始大小按客户端 SSE 内容帧的 `data` 字节总数统计，不含心跳和 `[DONE]`。日志裁剪不影响客户端接收的内容或上游用量统计。

**调试模式**默认关闭。在「设置 → 日志设置」开启后，新请求的每次尝试都会保存原始上游请求和最多 8 MiB 的原始响应，包括失败尝试和 SSE。到「日志 → 原始报文」排查。报文可能含敏感信息；排查后关闭开关并按需清空已有日志。

**内存预算**在请求结束和每 5 秒重算。取有效总内存的 1/16、512 MiB、扣除预留后可用内存的 1/4 三者中的最小值，预留量为总内存的 10% 和 64 MiB 中较大者。Linux 同时考虑 cgroup，Windows 使用物理内存，`GOMEMLIMIT` 可进一步收紧预算。无法取得总量时回退到 64 MiB。最早完成的请求优先淘汰，保留进行中的请求和最新完成的一条，因此这不是进程内存硬上限。
