# Octopus · 二进制快速开始 / Binary quick start

解压到可写目录，打开终端并进入该目录。以下命令只监听本机。
Extract the archive to a writable directory and open a terminal there. These commands bind to localhost only.

**Linux / macOS**

```bash
chmod +x ./octopus
OCTOPUS_SERVER_HOST=127.0.0.1 ./octopus start
```

**Windows PowerShell**

```powershell
$env:OCTOPUS_SERVER_HOST = '127.0.0.1'
.\octopus.exe start
```

## 首次使用 / First request

1. 打开 <http://127.0.0.1:8080>。新数据库使用 `admin` / `admin` 登录，**立即修改密码**。
   On a fresh database, sign in with `admin` / `admin` and **change the password immediately**.
2. 添加一个启用的对话渠道，填写供应商基础 URL、上游密钥和聊天模型。把渠道和模型加入分组 `demo`。
   Add an enabled chat channel with the provider base URL, upstream key and model. Add that channel/model pair to a group named `demo`.
3. 在「设置」创建允许访问 `demo` 的网关密钥。在另一个终端把它设为环境变量 `OCTOPUS_API_KEY`。
   In Settings, create an Octopus key for `demo`. Set `OCTOPUS_API_KEY` to that key in a second terminal.

按终端选择一组命令。先列出分组，再发送实际请求，后者会消耗上游额度。
Choose one shell below. List visible groups, then send a real request that uses provider credit.

**Bash**

```bash
curl http://127.0.0.1:8080/v1/models -H "Authorization: Bearer $OCTOPUS_API_KEY"
curl http://127.0.0.1:8080/v1/chat/completions \
  -H "Authorization: Bearer $OCTOPUS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"demo","messages":[{"role":"user","content":"Hello"}]}'
```

**PowerShell**

```powershell
$headers = @{ Authorization = "Bearer $env:OCTOPUS_API_KEY" }
Invoke-RestMethod http://127.0.0.1:8080/v1/models -Headers $headers
$body = '{"model":"demo","messages":[{"role":"user","content":"Hello"}]}'
Invoke-RestMethod http://127.0.0.1:8080/v1/chat/completions -Method Post -Headers $headers -ContentType 'application/json' -Body $body
```

## 数据与升级 / Data and upgrades

默认配置、SQLite 数据库和扩展在工作目录的 `data/` 下。用 Ctrl+C 正常停止，升级前备份整个目录和任何外部数据库。保留旧程序，从原工作目录启动新版。
By default, `data/` in the working directory holds configuration, SQLite data and extensions. Stop with Ctrl+C. Back up this directory and any external database before upgrading. Keep the old executable and restart from the same working directory.

[接入与排错](https://github.com/MUKAPP/octopus/blob/dev/docs/usage.md) · [部署与维护](https://github.com/MUKAPP/octopus/blob/dev/docs/deployment.md) · [English guide](https://github.com/MUKAPP/octopus/blob/dev/docs/guide.en.md) · [扩展开发](https://github.com/MUKAPP/octopus/blob/dev/docs/extensions/README.md) · AGPL-3.0 (`LICENSE`)
