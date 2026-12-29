# Octopus

[English](README.md) · 简体中文

Octopus 是可自托管的 LLM API 网关。客户端只需指定一个模型名，网关就能在多个供应商和密钥之间分配请求。你可以在管理面板配置路由、查看用量与费用、排查请求或安装扩展。

支持 OpenAI Chat Completions、Responses、Embeddings、Images 和 Anthropic Messages 接口，可在支持的对话协议之间转换。

- **路由**：轮询、随机、故障转移、加权分配、倍率优先，支持会话保持和多密钥切换。
- **计费**：按渠道、上下文长度和时段定价，保存前可试算费用。
- **排错**：在实时日志里逐次检查上游尝试，在数据分析里查看长期用量和重试情况。
- **扩展**：用路由策略筛选渠道，或编写扩展改写请求、管理配额、增加管理界面。

<details>
<summary>查看桌面和移动端首页（演示数据）</summary>

<p align="center">
  <img src="docs/screenshots/dashboard-zh.png" width="69%" alt="桌面端首页：今日用量、渠道巡检、近期请求和全年活跃度">
  <img src="docs/screenshots/mobile-zh.png" width="27%" alt="移动端深色首页：网关状态和今日用量趋势">
</p>

</details>

## 启动网关

**Docker**（Bash）：

```bash
docker run -d --name octopus -p 127.0.0.1:20001:8080 \
  -v "$(pwd)/data:/app/data" mukmiuikong/octopus:latest
```

使用仓库 [Compose 配置](docker-compose.yaml) 时，改在仓库根目录运行 `docker compose up -d`。两种方式都把数据保存在 `./data`，管理面板地址为 <http://127.0.0.1:20001>。`latest` 随 `dev` 更新，生产环境可[固定镜像版本](docs/deployment.md#升级与备份)。

**二进制**：[下载对应系统和架构的压缩包](https://github.com/MUKAPP/octopus/releases/tag/octopus-binaries)，解压后在可写目录执行 `OCTOPUS_SERVER_HOST=127.0.0.1 ./octopus start`（[Windows 启动方式](docs/deployment.md#选择启动方式)）。打开 <http://127.0.0.1:8080>，下方示例的端口也改为 `8080`。

使用全新数据库时，首次登录的用户名和密码均为 `admin`，**请立即修改密码**。

## 发出第一个请求

1. 在「渠道」选择对话协议，填写[供应商的基础 URL](docs/usage.md#渠道地址怎么填)、上游密钥和聊天模型，确保渠道和密钥均已启用。
2. 在「分组」创建 `demo`，将刚才的渠道和模型加入分组。客户端的 `model` 填分组名。
3. 在「设置」创建允许访问 `demo` 的 Octopus API 密钥，将它设为当前终端的 `OCTOPUS_API_KEY` 环境变量。这里用的是网关密钥，不是上游密钥。

以下 Bash 示例会向上游发出一次实际请求，可能产生费用。

```bash
curl http://127.0.0.1:20001/v1/chat/completions \
  -H "Authorization: Bearer $OCTOPUS_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"demo","messages":[{"role":"user","content":"你好"}]}'
```

成功时可在响应的 `choices[0].message.content` 看到回复。遇到错误？[按错误信息排查](docs/usage.md#请求不符合预期时)。

[客户端接入与路由](docs/usage.md) · [部署、配置与维护](docs/deployment.md) · [扩展开发](docs/extensions/README.md) · [贡献指南](CONTRIBUTING.md) · [AGPL-3.0](LICENSE)

本项目基于 [bestruirui/octopus](https://github.com/bestruirui/octopus)，使用 [AxonHub](https://github.com/looplj/axonhub) 适配协议，从 [models.dev](https://models.dev) 同步模型价格。
