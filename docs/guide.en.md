# Running Octopus

[Quick start](../README.md) · [简体中文：部署](deployment.md) · [简体中文：使用](usage.md)

## Start and configure the gateway

The [Compose file](../docker-compose.yaml) maps `127.0.0.1:20001` to container port `8080` and mounts `./data` at `/app/data`. The Docker command in the quick start uses the same ports and directory. Choose one method. To build a local image from the repository root, run `docker build -t octopus:local .` and use that tag instead of the published image.

For a [binary release](https://github.com/MUKAPP/octopus/releases/tag/octopus-binaries), extract the ZIP for your OS and CPU to a writable directory. Open a terminal there and start a local instance:

- Linux/macOS: `OCTOPUS_SERVER_HOST=127.0.0.1 ./octopus start`
- Windows PowerShell: `$env:OCTOPUS_SERVER_HOST = '127.0.0.1'; .\octopus.exe start`

Open <http://127.0.0.1:8080>. Keep using this working directory on restart so the gateway finds the same data. The rolling release replaces its files on each publication; keep the original archive if you need to roll back.

To run from source, install Go 1.27.5 or newer, Node.js 22.12+ and pnpm, then run from the repository root:

```bash
(cd web && pnpm install --frozen-lockfile && pnpm build)
go run main.go start
```

The build replaces `static/out/`, which Go embeds at compile time. For frontend work, run `pnpm dev` inside `web/` in a second terminal. Vite proxies `/api` to `http://127.0.0.1:8080` by default; set `VITE_PROXY_TARGET` to change it. Use the embedded console to check same-origin extension writes.

Outside Docker, the default listener is `0.0.0.0:8080`. Set `OCTOPUS_SERVER_HOST=127.0.0.1` for local use. Sign in with `admin` / `admin` on a new database and change the password before exposing the service. For a reverse proxy, use HTTPS, preserve the original Host (including port), cookies and authorization headers, and turn off buffering for SSE. If serving under a subpath, redirect to a trailing slash and strip the prefix before forwarding.

The first default start creates `data/config.json`. Pass `--config <path>` to use an existing file. Environment variables override file settings. Restart after changes.

| Setting | Environment variable | Default |
| --- | --- | --- |
| `server.host` / `server.port` | `OCTOPUS_SERVER_HOST` / `OCTOPUS_SERVER_PORT` | `0.0.0.0` / `8080` |
| `database.type` / `database.path` | `OCTOPUS_DATABASE_TYPE` / `OCTOPUS_DATABASE_PATH` | `sqlite` / `data/data.db` |
| `log.level` | `OCTOPUS_LOG_LEVEL` | `info` |
| `extensions.audit_retention_days` | `OCTOPUS_EXTENSIONS_AUDIT_RETENTION_DAYS` | `30` (1–3650) |

For MySQL or PostgreSQL, create the database first and set the type to `mysql` or `postgres` and the path to its DSN. Startup initializes and migrates tables. Relative database paths resolve against the working directory, not the configuration directory.

## Connect clients

Use a provider's base URL (for example `https://api.openai.com/v1`), credentials and real model name on the **channel**. Do not append `/chat/completions` to the base URL. Add channel/model pairs to a **group**. Enable at least one member channel and its upstream key; groups have no enable switch. Clients use the group name and an **Octopus key** from Settings.

- For OpenAI clients, use `http://127.0.0.1:20001/v1` with Compose or `http://127.0.0.1:8080/v1` with a local binary. For a Codex custom provider, use the Responses wire API.
- For Anthropic clients, set `ANTHROPIC_BASE_URL` to the gateway URL **without** `/v1`, `ANTHROPIC_AUTH_TOKEN` to the Octopus key, and `ANTHROPIC_MODEL` to a group name.
- Use `Authorization: Bearer …` or `x-api-key`. Check `GET /v1/models` for groups visible to the key. Then make a real request to check upstream access.

Under `/v1`, POST to `/chat/completions`, `/responses`, `/messages`, `/embeddings`, `/images/generations`, `/images/edits` or `/images/variations`. The OpenAI Embeddings channel only accepts embeddings; Anthropic only accepts chat. OpenAI Chat, Responses, Gemini and Doubao have adapters for all three task types. AnyRouter selects a protocol by upstream model name. Verify that the provider and model support the operation. See [client examples](usage.md#客户端怎么填) and the [compatibility table](usage.md#渠道地址怎么填) (中文).

Groups support round robin, random, failover, weighted and lowest-multiplier-first routing. A lower multiplier wins in the last mode, with lower channel priority numbers breaking ties. The multiplier affects routing, **not billing**. Costs use the actual model, applicable channel, tier and time rules, and upstream usage before extension rewrites. An API key's concurrency limit is per process; `0` means unlimited. Excess requests wait in order, including while a stream holds its slot.

Session affinity favors the last successful channel for the same Octopus key and group. Each success refreshes the timer. Set the duration to `0` to disable both lookups and writes. A shorter duration also applies to existing entries; increasing it does not extend them until the next success.

## Troubleshoot a request

Read the gateway's `message` before changing provider settings. If an upstream actually responded, inspect its status and the individual attempt in Logs. When routing skips several keys in a row, the list groups progress updates. The request history still records each decision.

| Gateway error | Check |
| --- | --- |
| 401 `Authentication failed` | Use the Octopus key, not a provider key. Other 401 messages can indicate a disabled or expired key or a cost limit. |
| 400 `model not supported` | Add the group name to the key's allowed models. |
| 404 `model not found` | Check the exact group name, including any inbound extension rewrite. |
| 503 `no available channel` | Check group membership, enabled channels and route filters. Listing a group does not test its channels. |

For a stalled stream, try a direct connection first. If that works, check [proxy buffering and timeouts](deployment.md#反向代理).

## Install an extension

Copy the [example directory](../examples/extensions/minimal-field-rewrite/) to `data/extensions/minimal-field-rewrite/`, keeping the `1.0.0` subdirectory. The default extension root is beside the configuration file; `--extensions-dir` overrides it. Scanning does not run the code.

1. In Extensions, scan for available packages. Run an offline test with ID `minimal-field-rewrite`, version `1.0.0`, stage `onOutboundRequest` and protocol `openai/chat_completions`. Manually enter the JSON body from the quick start. Look for `rewrite_request` and a patched temperature of `0.2`.
2. Review the package, grant `request.read.outbound`, `request.write.outbound` and `config.read`, install and enable it. Bind it to a test channel that supports temperature. Use `observe` to log decisions and `enforce` to apply them.
3. Check the audit records after a request. Disable the binding to stop applying the rule. A required enforcing binding can still block traffic if the package is disabled or missing.

UI grants are separate. To try an [isolated page](../examples/extensions/package-info/), install `package-info@1.0.0` and grant it `isolated` access to the `admin` surface. Open **Package Info** in the navigation to see its name and version. No routing binding is needed.

Only approve trusted code for same-page execution. Open `/?safe-ui=1` to recover the built-in console. See the [extension development guide (中文)](extensions/README.md) for server hooks, UI modules, upgrades and rollback.

## Operate and recover

- **Response mode:** Log cards and details label requests as **Streaming** or **Non-streaming**. Both show total duration. Only streaming requests show time to first token and output speed.
- **Logs:** Live bodies are in memory. Up to 100 completed requests are retained, subject to a dynamic memory budget. Standard responses over 256 KiB become previews. Debug mode captures sensitive raw requests and up to 8 MiB of each upstream response. Disable it and clear logs after diagnosis. Local image previews under `log-images/` have a separate 512 MiB budget. Clearing logs does not clear persistent usage metadata or extension audits.
- **Streaming logs:** Standard logs store the assembled response, not a history of events. If the logging budget forced entire blocks to be dropped during assembly, the original size counts client-facing SSE `data` bytes, excluding heartbeats and `[DONE]`. Preview limits do not affect delivery or upstream usage accounting.
- **Pin a release:** The `latest` and `dev` Docker tags track builds from `dev`. For repeatable deployment, use `mukmiuikong/octopus@sha256:<digest>` with the actual image digest in Compose or `docker run`. Record the previous digest before upgrading.
- **Upgrade:** Stop gracefully to flush pending statistics. Back up the configuration, database and extension files. For Compose, change the pinned reference if needed, then run `docker compose pull && docker compose up -d`. For `docker run`, pull the new image and recreate the container with the same data mount, ports and environment.
- **Rollback:** Check sign-in, model visibility and one real request. If rollback is necessary, stop all writers and restore the previous executable or image **and** its matching pre-upgrade data, configuration and extensions. Startup can migrate the database. Restoring a backup loses later writes.
- **Reset a password:** With the service stopped and database backed up, run `./octopus passwd --config data/config.json -- '<new-password>'` using the original working directory and database environment. This runs database initialization and migrations, then updates the existing account. Use a private terminal: arguments may appear in history and process listings. Restart the service.
- **Compact SQLite:** Stop all users of the database and back up the database and any `-wal` and `-shm` files together. Allow space for a full copy. Run `./octopus database compact --config data/config.json`. It validates the compact copy before replacing the original and enables incremental reclamation. Restart after success.

For container deployments, use the [one-off Compose commands](deployment.md#容器内执行维护命令) with the original mount and environment instead of running a second gateway.
