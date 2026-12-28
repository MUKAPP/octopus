<div align="center">

<img src="web/public/logo.svg" alt="Octopus Logo" width="120" height="120">

### Octopus

**A Simple, Beautiful, and Elegant LLM API Aggregation & Load Balancing Service for Individuals**

 English | [简体中文](README_zh.md)

</div>

## ✨ Features

- 🔀 **Multi-Channel Aggregation** - Connect multiple LLM provider channels with unified management
- 🔑 **Multi-Key Support** - Support multiple API keys for a single channel
- ⚡ **Smart Selection** - Multiple endpoints per channel, smart selection of the endpoint with the shortest delay
- ⚖️ **Load Balancing** - Automatic request distribution for stable and efficient service
- 🔄 **Protocol Conversion** - Seamless conversion between OpenAI Chat / OpenAI Responses / Anthropic API formats
- 💰 **Price Sync** - Automatic model pricing updates
- 🔃 **Model Sync** - Automatic synchronization of available model lists with channels
- 📊 **Analytics** - Comprehensive request statistics, token consumption, and cost tracking
- 🎨 **Elegant UI** - Clean and beautiful web management panel
- 🗄️ **Multi-Database Support** - Support for SQLite, MySQL, PostgreSQL

## 🚀 Quick Start

### 🐳 Docker

Run directly:

```bash
docker run -d --name octopus -v /path/to/data:/app/data -p 8080:8080 mukmiuikong/octopus:latest
```

Or use docker compose:

```bash
wget https://raw.githubusercontent.com/MUKAPP/octopus/refs/heads/dev/docker-compose.yaml
docker compose up -d
```

To build the image locally from the repository root:

```bash
docker build -t octopus:local .
```

The Dockerfile uses the repository root as its build context and includes the current frontend and backend sources.

### 🔄 Update Docker Image

The settings page compares the Docker Hub `latest` image with its same-digest `dev-<short-sha>` tag. It reports an update only to containers built as `dev-<short-sha>`.

For Docker Compose deployments:

```bash
docker compose pull && docker compose up -d
```

For `docker run` deployments, pull the image and recreate the container with the original `docker run` command so its ports, volumes, and other options are retained:

```bash
docker pull mukmiuikong/octopus:latest
```

### 🛠️ Build from Source

**Requirements:**

- Go 1.27.5+
- Node.js 20.19+ or 22.12+
- pnpm

```bash
# Clone the repository
git clone https://github.com/MUKAPP/octopus.git
cd octopus
# Build frontend; output is written to static/out
cd web && pnpm install && pnpm run build && cd ..
# Start the backend service
go run main.go start
```

> 💡 **Tip**: The frontend build artifacts are embedded into the Go binary, so you must build the frontend before starting the backend.

**Release Artifacts**

The release script builds the eight platform archives consumed by the binary workflow and prepares the Linux binaries used by the release Docker images:

```bash
bash scripts/build.sh release
```

Archives are written to `build/archives/`; Docker build inputs are written to `build/docker/`.

**Development Mode**

```bash
cd web && pnpm install && VITE_PROXY_TARGET="http://127.0.0.1:8080" pnpm run dev
## Open a new terminal, start the backend service
go run main.go start
## Access the frontend at
http://localhost:5173
```

### 🔐 Default Credentials

After first launch, visit <http://localhost:8080> and log in to the management panel with:

- **Username**: `admin`
- **Password**: `admin`

> ⚠️ **Security Notice**: Please change the default password immediately after first login.

**Reset a forgotten password:**

Stop the service gracefully and back up its database before running `octopus passwd --config <path-to-config> -- <new-password>`. Replace the placeholders with the existing configuration path and the new password, quoting shell arguments as needed. With the source checkout, use `go run main.go passwd` with the same arguments.

Run from the same working directory and with the same `OCTOPUS_DATABASE_*` environment overrides as the service: relative database paths are resolved from the working directory, not the configuration directory. Omitting `--config` uses `data/config.json`; if that file is missing, the normal configuration loader may create it. The command uses normal database initialization, including schema migrations, then hashes the new password and updates the existing user without requiring the old password. It does not create a user when none exists.

Restart the service after success, because a running server keeps the user password hash in memory. The password argument may appear in shell history and process listings; run this only in a trusted local environment and avoid recording the command. The `--` separator allows passwords beginning with a hyphen.

### 📝 Configuration File

The configuration file is located at `data/config.json` by default and is automatically generated on first startup.

**Complete Configuration Example:**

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

**Configuration Options:**

| Option | Description | Default |
| -------- | ------------- | --------- |
| `server.host` | Listen address | `0.0.0.0` |
| `server.port` | Server port | `8080` |
| `database.type` | Database type | `sqlite` |
| `database.path` | Database connection string | `data/data.db` |
| `log.level` | Log level | `info` |

**Database Configuration:**

Three database types are supported:

| Type | `database.type` | `database.path` Format |
| ------ | ----------------- | ----------------------- |
| SQLite | `sqlite` | `data/data.db` |
| MySQL | `mysql` | `user:password@tcp(host:port)/dbname` |
| PostgreSQL | `postgres` | `postgresql://user:password@host:port/dbname?sslmode=disable` |

**MySQL Configuration Example:**

```json
{
  "database": {
    "type": "mysql",
    "path": "root:password@tcp(127.0.0.1:3306)/octopus"
  }
}
```

**PostgreSQL Configuration Example:**

```json
{
  "database": {
    "type": "postgres",
    "path": "postgresql://user:password@localhost:5432/octopus?sslmode=disable"
  }
}
```

> 💡 **Tip**: MySQL and PostgreSQL require manual database creation. The application will automatically create the table structure.

**SQLite Storage Notes:**

- Lightweight request metadata is stored in `request_metadata` after each scheduled relay request finishes and retained indefinitely. It includes model and identity snapshots, protocol/task/stream/reasoning attributes, token usage (including reported cache read/write and reasoning tokens), cost and timing, normalized result categories and HTTP status, plus typed channel-attempt metadata. Request/response bodies, images, headers, credential values and free-form upstream error bodies are excluded. Metadata is included with `include_stats` backups; clearing the live log window or deleting a channel/API key does not delete historical metadata. Detailed analytics starts with newly collected records, while existing daily aggregates retain their historical coverage.

- Relay log bodies are kept in an in-memory store, not in `config.json` or the database. Request bodies are stored in full with no per-request size limit. Completed records are kept up to 100 entries and a memory-adaptive budget for their stored request and response bodies, whichever is reached first; the oldest completed records are evicted first, while the newest completed record and in-flight requests are always kept even if the newest record alone exceeds the budget. Standard response bodies are capped at 256 KiB (262144 bytes): a small response is stored byte-for-byte, while an oversized valid JSON response is stored as a lossy but still parseable structured preview. Small diagnostic fields such as `model`, `id`, `status`, `object`, `usage` and `finish_reason` are kept regardless of their position in the response; large strings, arrays, objects and base64 fields are trimmed to bounded per-field limits, and any field or key that cannot fit is omitted. The saved size, original size and the omitted JSON Pointer paths are reported through `response_content_preview`; the full response text is not retained. Non-JSON and invalid UTF-8 responses keep only the valid leading bytes. Error messages and per-attempt diagnostics are never truncated.
- The completed-body budget is recalculated on completion and every 5 seconds, using system memory samples cached for at most 1 second. The capacity ceiling is 1/16 of effective total memory, capped at 512 MiB; an already configured `GOMEMLIMIT` can further constrain the effective total, but is never changed by this feature. A reserve of the larger of 10% of total memory or 64 MiB is kept for the system and forwarding; the pressure ceiling is one quarter of the remaining space after subtracting that reserve from currently available memory (zero if insufficient). The smaller ceiling wins. Linux uses `MemAvailable` and the tightest visible cgroup v1/v2 ancestor limits and headroom; Windows uses available physical memory. If detection is incomplete, known limits are retained conservatively; if no total can be detected or the platform is unsupported, the budget falls back to 64 MiB with a warning. This is a retention budget, not a process RSS limit, and eviction does not force GC or guarantee an immediate RSS drop.
- Each SQLite connection's page cache is capped at 8 MiB (`cache_size(-8192)`), so several connections cannot accumulate hundreds of MiB of cache on a small machine. On very small hosts you can also set a Go runtime soft limit for the process, for example `GOMEMLIMIT=300MiB`; it only bounds memory managed by Go and is not a hard limit for the process or container.
- A plain `DELETE` only produces reusable free pages. Background maintenance runs a bounded SQLite incremental reclamation pass every 10 minutes, including when `relay_logs` is already empty; it reclaims at most 2048 pages (about 8 MiB) per pass without `VACUUM`. Reclaiming the full space of a large existing database may take many hours. It requires `auto_vacuum=2`; legacy mode `0` is handled by the offline compact-copy command.
- Reclamation runs once on startup, has a 30-second deadline per pass, and never overlaps itself. A non-blocking PASSIVE WAL checkpoint follows each pass; active readers can delay physical shrinkage, and the WAL file is not forcibly truncated. MySQL and PostgreSQL are skipped.
- To compact an existing SQLite database:
  1. Stop the service, then back up `data.db`, `data.db-wal` and `data.db-shm` to another location.
  2. Ensure enough free space for the compacted copy, SQLite overhead and a safety margin. A highly sparse database can need far less space than the original file, but the required size is not fixed.
  3. Run `octopus database compact --config <path-to-config>`. The command checkpoints the source, writes `VACUUM INTO` to a temporary sibling, runs `quick_check`, verifies `auto_vacuum=2` and `freelist_count=0`, then atomically replaces the original only after validation succeeds.
     The validated copy is synced before replacement. Windows uses a same-volume `MoveFileEx` replacement with `WRITE_THROUGH`; other platforms sync the parent directory after renaming. Persistence errors are returned to the caller.
  4. Only after it succeeds, start the new version and wait for the migration to finish.
- Never run `database compact` against a bind-mounted volume while the container is still running.

### 🌐 Environment Variables

All configuration options can be overridden via environment variables using the format `OCTOPUS_` + configuration path (joined with `_`):

| Environment Variable | Configuration Option |
| --------------------- | --------------------- |
| `OCTOPUS_SERVER_PORT` | `server.port` |
| `OCTOPUS_SERVER_HOST` | `server.host` |
| `OCTOPUS_DATABASE_TYPE` | `database.type` |
| `OCTOPUS_DATABASE_PATH` | `database.path` |
| `OCTOPUS_LOG_LEVEL` | `log.level` |
| `OCTOPUS_RELAY_MAX_SSE_EVENT_SIZE` | Maximum SSE event size (optional) |
| `OCTOPUS_IMAGES_BODY_MEMORY_THRESHOLD_MB` | Images request body in-memory threshold. If exceeded, it will be spooled to a temporary file (optional, default 16) |
| `OCTOPUS_IMAGES_BODY_MAX_MB` | Images request body maximum size. Requests above this limit are rejected (optional, default 256) |
| `OCTOPUS_IMAGES_BODY_TMP_DIR` | Images request body temporary directory (optional, default `./cache`) |
| `OCTOPUS_IMAGES_BODY_TMP_CLEANUP_HOURS` | Startup cleanup threshold for temporary files (optional, default 24) |

## 📸 Screenshots

### 🖥️ Desktop

<div align="center">
<table>
<tr>
<td align="center"><b>Dashboard</b></td>
<td align="center"><b>Channel Management</b></td>
<td align="center"><b>Group Management</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-home.png" alt="Dashboard" width="400"></td>
<td><img src="web/public/screenshot/desktop-channel.png" alt="Channel" width="400"></td>
<td><img src="web/public/screenshot/desktop-group.png" alt="Group" width="400"></td>
</tr>
<tr>
<td align="center"><b>Price Management</b></td>
<td align="center"><b>Logs</b></td>
<td align="center"><b>Settings</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/desktop-price.png" alt="Price Management" width="400"></td>
<td><img src="web/public/screenshot/desktop-log.png" alt="Logs" width="400"></td>
<td><img src="web/public/screenshot/desktop-setting.png" alt="Settings" width="400"></td>
</tr>
</table>
</div>

### 📱 Mobile

<div align="center">
<table>
<tr>
<td align="center"><b>Home</b></td>
<td align="center"><b>Channel</b></td>
<td align="center"><b>Group</b></td>
<td align="center"><b>Price</b></td>
<td align="center"><b>Logs</b></td>
<td align="center"><b>Settings</b></td>
</tr>
<tr>
<td><img src="web/public/screenshot/mobile-home.png" alt="Mobile Home" width="140"></td>
<td><img src="web/public/screenshot/mobile-channel.png" alt="Mobile Channel" width="140"></td>
<td><img src="web/public/screenshot/mobile-group.png" alt="Mobile Group" width="140"></td>
<td><img src="web/public/screenshot/mobile-price.png" alt="Mobile Price" width="140"></td>
<td><img src="web/public/screenshot/mobile-log.png" alt="Mobile Logs" width="140"></td>
<td><img src="web/public/screenshot/mobile-setting.png" alt="Mobile Settings" width="140"></td>
</tr>
</table>
</div>

## 📖 Documentation

### 📡 Channel Management

Channels are the basic configuration units for connecting to LLM providers.

**Extension routing:** `defer_candidate` postpones the current key, or all remaining candidates on the channel with `scope: "channel"`. The second pass ignores soft deferrals but still applies hard skips, rejections and quota checks. A channel-wide skip takes precedence over a key-only skip.

**Key selection and recovery:** Channels retain the group's scheduling order. Within each channel, enabled, non-empty keys outside the five-minute 429 cooldown are tried in ascending accumulated cost order; retryable failures continue to the next key or channel. Once normal candidates are exhausted, a second pass may retry previously deferred keys and circuits even before their cooldown expires. This also lets a single-key channel recover on the next request. If the first pass cannot start any attempt and every deferred selection is blocked by the circuit breaker, all those channel/key/upstream-model circuits are reset to Closed, including active half-open entries. This request's second pass remains admitted even if another request immediately trips or claims a circuit again. The reset is limited to those selections and never enables disabled keys. Mixed 429-cooldown cases and requests that already started an attempt retain the existing single-probe behavior. Each channel/key/upstream-model combination is forwarded at most once per request. Ordinary failed probes retain the circuit's backoff history; successful probes and the all-circuits-blocked reset clear it. A finalized response stops further retries.

**Upstream streaming errors:** When an upstream returns a plain JSON error object with HTTP 2xx, even if labeled as SSE, the relay captures the complete error body up to 1 MiB before stream decoding discards it. The existing error path returns the specific cause and logs the actual HTTP status instead of replacing it with an empty-response error. Normal SSE reading and cancellation, timeout, and transport-error semantics remain unchanged.

Client errors and live logs omit recognized gateway request dumps and tracebacks. Error messages, attempt diagnostics and final log errors are each limited to 4096 bytes, with `[truncated]` marking text shortened at a UTF-8 boundary. Oversized errors are rebuilt in the client protocol. Raw debug captures retain their separate limits and may contain sensitive information.

**Debug logging:** Enable **Debug mode** under Settings → Log Settings (off by default) to capture each new request’s original upstream request and response bodies by channel attempt. **Raw bodies** in log details includes failed attempts and original SSE. Requests are stored in full; each attempt retains up to 8 MiB (8388608 bytes) of its raw response. When this storage limit is exceeded, a warning makes clear that downloads contain only the retained prefix. Capture completeness records whether HTTP body EOF was observed; successful requests without confirmed EOF show a neutral notice without claiming content is missing. Text previews in both standard and raw views display at most 20,000 Unicode characters. Copy and download use all stored content, independently of the display limit. All attempt bodies share the existing log memory budget, 100-completed-record limit, and cleanup lifecycle, and remain in memory only. Disabling the setting affects new requests; existing debug bodies are removed with their logs.

**Responses streaming compatibility:** Completed function calls always include a JSON arguments string; calls without arguments finish with `"{}"`. Reasoning items are marked completed in both item completion events and the final response snapshot. AnyRouter Gemini `*-cc-format` tool calls preserve the original thinking text and signatures when replayed from Responses `reasoning.encrypted_content`, so tool results retain their required reasoning context.

**Base URL Guide:**

The program automatically appends API paths based on channel type. You only need to provide the base URL:

| Channel Type | Auto-appended Path | Base URL | Full Request URL Example |
| -------------- | ------------------- | ---------- | -------------------------- |
| OpenAI Chat | `/chat/completions` | `https://api.openai.com/v1` | `https://api.openai.com/v1/chat/completions` |
| OpenAI Responses | `/responses` | `https://api.openai.com/v1` | `https://api.openai.com/v1/responses` |
| OpenAI Images | `/images/generations`, `/images/edits`, `/images/variations` | `https://api.openai.com/v1` | `https://api.openai.com/v1/images/generations` |
| Anthropic | `/messages` | `https://api.anthropic.com/v1` | `https://api.anthropic.com/v1/messages` |
| Gemini | `/models/:model:generateContent` | `https://generativelanguage.googleapis.com/v1beta` | `https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent` |
| AnyRouter | Auto-routed by model (`*-cc-format` / `claude-*` → `/v1/messages`, `gemini-*` → `/v1beta/models/:model:generateContent`, others → `/v1/responses`; models list via `/v1/models`) | `https://anyrouter.top` | `https://anyrouter.top/v1/responses`, `https://anyrouter.top/v1/messages`, `https://anyrouter.top/v1beta/models/gemini-4-neon:generateContent` |

> 💡 **Tip**: No need to include specific API endpoint paths in the Base URL - the program handles this automatically.

---

### 📁 Group Management

Groups aggregate multiple channels into a unified external model name.

**Core Concepts:**

- **Group name** is the model name exposed by the program
- When calling the API, set the `model` parameter to the group name

**Load Balancing Modes:**

| Mode | Description |
| ------ | ------------- |
| 🔄 **Round Robin** | Cycles through channels sequentially for each request |
| 🎲 **Random** | Randomly selects an available channel for each request |
| 🛡️ **Failover** | Prioritizes high-priority channels, switches to lower priority only on failure |
| ⚖️ **Weighted** | Distributes requests based on configured channel weights |
| 💸 **Rate Priority** | Selects the lowest multiplier first; equal multipliers use the lowest channel priority value |

Channel multipliers and priorities can be configured in channel settings. Channel priority defaults to `0` and only breaks ties between equal multipliers in Rate Priority mode; lower values run first. When automatic synchronization is enabled, Sub2API channels also fetch the effective multiplier for the selected API key; failures preserve the existing value. The channel list marks successfully synchronized multipliers inside the rate capsule; manually changing the multiplier clears that marker.

Editing a channel accepts a multiplier of `0` or any positive value; negative values are rejected. In Rate Priority mode, `0` sorts before positive multipliers and remains `0` in group/log displays and backup export/import. New channels still default to `1`. Multipliers control selection and are recorded in logs; costs use the effective price of the upstream model, so setting a multiplier to `0` does not make billed usage free.

> 💡 **Example**: Create a group named `gpt-4o`, add multiple providers' GPT-4o channels to it, then access all channels via a unified `model: gpt-4o`.

---

### 💰 Price Management

Manage model pricing information in the system.

**Data Sources:**

- The system periodically syncs model pricing data from [models.dev](https://github.com/sst/models.dev)
- When creating a channel, if the channel contains models not in models.dev, the system automatically creates pricing information for those models on this page, so this page displays models that haven't had their prices fetched from upstream, allowing users to set prices manually
- Manual creation of models that exist in models.dev is also supported for custom pricing

**Price Priority:**

| Priority | Source | Description |
|:--------:|--------|-------------|
| 🥇 High | This Page | Prices set by user in price management page |
| 🥈 Low | models.dev | Auto-synced default prices |

**Extension pricing and billing:** Each request keeps the `model.price_quote` extension version and configuration active at its start. Reloads affect only new requests. An extension can override the `input`, `output`, `cacheRead` and `cacheWrite` base rates. Omitted rates inherit their defaults, and channel, tier and time-based rules still apply. If no default price exists (including an unpriced placeholder), `ctx.defaultFound` is `false`, both input and output rates are required and omitted cache rates are zero. Explicit `0` is valid. If no rates are provided or any supplied rate is not a finite, non-negative number, the entire quote falls back to the default.

Billing and statistics use upstream usage captured before any response rewrite. Streaming counts are cumulative: the latest value for each field within an attempt replaces earlier values. Response patches cannot modify `usage`, `response.usage`, `message.usage` or `usageMetadata`.

Streaming extension rewrites have a shared 25 ms deadline per event and a cumulative 250 ms processing budget per upstream attempt. Events larger than 64 KiB or beyond 8 MiB of processed stream data pass through unchanged. Invalid, conflicting or over-budget rewrites are ignored while earlier valid rewrites remain; protocol IDs, model, usage, errors and termination fields are protected, including changes made through parent objects. Terminal frames remain read-only, and choice/block termination does not prevent reading later usage frames.

Stream bindings in `observe` mode run asynchronously against copied upstream events, before any rewrite. Each attempt has one consumer and a queue of at most 32 events (2 MiB of queued event data), with its own 25 ms per-subscription deadline and shared 250 ms processing budget. Full queues, size/budget limits and stream closure discard observations without waiting or affecting forwarding, billing or quota settlement. `stream_summary` audits expose `stream_enqueued`, `stream_processed`, `stream_dropped` and `stream_budget_exceeded`; counts are per stream, not billable usage. Cancellation closes the queue and interrupts its current subscription.

`onError` receives independent `responseCommitted` and `retryable` flags: headers/heartbeats can be committed while fallback is still allowed, but written response content, terminal events, client write failures or request cancellation prevent retry. A `retry` decision remains advisory and uses the host's existing scheduler; it cannot replay committed content or bypass quota settlement.

> 💡 **Tip**: To override a model's default price, simply set a custom price for it in the price management page.

---

### 🧩 Extension Installation and Bindings

- The manifest's `priority` defaults to `100`. Lower values run first, including an explicit `0`.
- Business providers declare `scope: global` (also the default), `channel:<positive ID>` for `channel.validate`, or `model:<name>` for `model.price_quote` (normalized to lowercase). Other scope dimensions are rejected. Channel creation has no assigned ID and only uses global validators; updates pass the existing ID. Distinct scopes coexist; activating overlapping providers without arbitration fails atomically. Existing unresolved conflicts fall back to the built-in implementation in the overlapping scope.
- In **Business Providers**, select an installed extension, **Built-in**, or conflict-free automatic resolution. `PUT /api/v1/extensions/providers/:point` accepts `extension_id` (ID, the `builtin:<point>` default-provider ID, or empty for automatic) and its own `expected_revision` (`0` initially; returned by `GET /api/v1/extensions/providers`). A selection applies only to that provider's declared scope; a disabled, missing or incompatible selected extension falls back to built-in, never another extension. Selections are persisted separately from extension configuration and are not exported/imported as authorization.
- To disable model synchronization, a server extension declares `providers: [{point: core.model.sync, operation: disable, scope: global}]` without a provider function. This point only supports global disable. Both manual `/api/v1/channel/sync` and scheduled `sync_llm_interval` check the same gate before network calls, multiplier/model writes or cleanup. The manual endpoint returns HTTP 409 while disabled; scheduled ticks skip work while retaining their interval. Disabling/uninstalling the extension or selecting **Built-in** restores synchronization for subsequent invocations; already-started work finishes with its original decision.
- Configuration replaces top-level fields in order: package defaults, instance configuration, then a single binding override. Bindings are validated independently. Installation, rollback and instance configuration changes recheck existing bindings, including disabled ones. Set `configSchema.additionalProperties: false` to reject undeclared fields.
- Use `constraints: [{left: lower, op: "<", right: upper}]` under `configSchema` to compare two distinct `integer` or `number` fields declared in `properties`. Supported operators are `<`, `<=`, `>` and `>=`. Missing optional fields skip the comparison; list mandatory fields in `required`.
- Send `expected_revision` in the JSON body of management writes (as a query parameter for DELETE). Use `0` for a new installation. Replacing, enabling, disabling, configuring, changing permissions, rolling back, uninstalling or granting/revoking UI access checks `extension.revision` and advances the instance revision on success. Binding creation also checks the instance revision (`0` when no instance is installed). Updating or deleting a binding checks its own `revision`. Do not use the top-level snapshot revision. On HTTP 409, reload and review the changes before resubmitting.
- Installation and rollback validate the candidate package, configuration and bindings, compile it, run declared hooks with isolated smoke requests, and prepare the snapshot inside the transaction. Preparation or commit failures keep the previous active version. Installation accepts `trial_runs` (up to 32 inputs in the offline dry-run format) instead of the default smoke requests, using candidate configuration and permissions; `config_override` can validate binding configuration. Release trials share an initially empty in-memory KV with the granted read/write interfaces; historical dry-runs remain read-only. Trials do not access the network, charge quotas, or write production KV or audits. Task, provider and action exports are checked during compilation; provider/action business inputs still require separate acceptance checks.
- Release history keeps `config_json` and `granted_permissions_json` as immutable first-install snapshots; `effective_config_json` and `effective_granted_permissions_json` record the state when leaving a version. Rollback restores the last effective configuration when available; rolling back to the current version leaves configuration unchanged. Permissions are intersected with the current grants and target requests, so rollback does not restore revoked permissions, UI trust, consumed quota or private KV. Old compilation-cache references are released while in-flight requests retain their snapshots; historical packages remain on disk for rollback.
- Instances must share one database, and deployment must distribute packages with matching versions and digests to every instance. Management writes advance a shared snapshot revision in the same transaction; background synchronization follows it every 5 seconds while in-flight requests retain their snapshots. An instance missing a package switches to an unavailable view of that revision: matching `required` / `enforce` bindings block according to `on_mismatch` instead of using the old package. Loading retries automatically after package distribution. Reloading the same revision does not re-register tasks; preparation or commit failures retain the previous snapshot.
- Each `tasks` entry can declare `executionMode: single_instance` (default) or `per_instance`, alongside `intervalSeconds`, `timeoutMs` and `runOnStart`. Single-instance mode uses the database clock and a cross-version lease to admit a task at most once per interval. Completion retains the next eligible time; leases expire after an instance exits. This does not guarantee exactly-once business effects or crash catch-up. Per-instance mode runs on every instance while checking the shared revision and preventing local reentry. Hot updates, permission revocation, disabling, uninstalling and manager shutdown remove schedules and invalidate queued old callbacks. Configuration imports suppress `runOnStart` on peer synchronization too.
- On SQLite, transient lock contention triggers bounded retries of task admission and lease release. Each admission retry rechecks the shared revision and lease in a new transaction. It does not rerun the task hook.
- Packages with a private-state format can declare `stateSchemaVersion`. If existing KV is present and the format changes, the target's `compatibleStateVersions` must include the current format (an empty string represents an undeclared or unknown format after reinstallation). The host does not run package migrations. Paired UI can declare a semantic-version range such as `ui.client.serverVersions: ">=1.0.0 <2.0.0"`. Mismatches suppress UI contributions and assets, with the reason returned in the UI manifest's `unavailable` list; independent grants remain unchanged. Files are limited to 8 MiB and packages to 64 MiB; digests, compilation and asset responses consume the same scanned bytes.
- `POST /api/v1/extensions/bindings` enables a binding by default. Set `enabled: false` to create an inactive binding, even when `required: true`.
- The extension center's **Bindings** tab edits existing bindings and filters invalid records. `PUT /api/v1/extensions/bindings/:id` is a partial update: omitted fields are preserved; explicit `false` and empty JSON strings clear the corresponding values. Missing packages and deleted channel/group/API-key IDs are reported without removing the binding. Invalid records can be disabled or deleted. An enabled `required` binding in `enforce` mode still blocks matching requests when its extension is missing or unavailable; `observe` retains audit-only behavior. Pure host-quota bindings do not need a running extension.
- **Configuration import / export** uses `GET /api/v1/extensions/configuration/export` and `POST /api/v1/extensions/configuration/import`. The version-1 document contains instance configuration with package version/digest/revision and binding records with their own revisions. Import is atomic: existing records require matching revisions, and installed packages must match version and digest. Binding IDs identify existing local records; missing records receive new local IDs, returned in `created_bindings`. New bindings are not matched against IDs allocated earlier in the same import. Missing instances are listed in `skipped_extensions`; their bindings are retained with JSON-object overrides for later schema validation after installation. Backups exclude package code, permissions, UI trust and extension enable state. Import never installs/enables extensions, changes grants, loads package entrypoints or triggers `runOnStart`; already-enabled periodic tasks continue with the new configuration at their next scheduled tick. The import view refreshes management data without reloading trusted UI modules; click **Refresh** separately to apply UI configuration. After a conflict, refresh and re-export current revisions before reapplying changes. Version rollback and historical request dry-runs remain in their existing installed-extension and dry-run views.
- The channel overview applies `match_json.channel_ids` even to global bindings. A channel binding also includes its `scope_id`. Other filters are evaluated per request.
- Channel create/update accepts `extension_bindings` (up to 64 new bindings). Each draft includes `extension_id`, the instance `expected_revision`, `enabled`, `required`, `mode`, `on_mismatch`, and optional `config_override_json` / `quota_json`. The host sets the channel scope. Channel changes, keys, affected group items and new bindings share one transaction; validation, snapshot preparation or commit failure rolls back all changes and preserves the active snapshot and channel caches. A stale extension revision returns HTTP 409. Existing binding edits remain separate management operations.
- Authorized `ui.settings`, `ui.channel_form` and `ui.log_panels` declaration IDs are rendered by host components, including packages without a client entrypoint. Settings use `configSchema`; channel forms add protection with the channel save, retain sparse binding overrides and let fields inherit instance values. Effective configuration labels distinguish package defaults, stored instance fields and channel overrides. Instance saves currently store merged configuration, so those stored fields are labeled as instance configuration even when equal to a package default. No package script is imported for these declarations.
- UI grants require an installed extension and are independent of the backend enable switch. Uninstalling revokes UI grants on all surfaces but preserves release history. Reinstalling the same ID and version requires the original package and fresh UI approval. Publish a new version if the contents change.
- The admin console syncs UI grants and configuration after changes and when you click **Refresh** in the extension center. A failed refresh keeps the last successful manifest for the current login. Isolated pages use `isolated:<extension-id>` and update in place. Once `trusted-page` modules start loading, changes to the module set, effective configuration or granted capabilities prompt the administrator to reload the page. Open `?safe-ui=1` to manage extensions without loading their UI.
- During `setup`, `ctx.ui.original(id)` returns the unmodified React component for every target reported by `ctx.ui.has(id)`. Lazy-loaded pages and cards still load on demand.
- In `ctx.ui.add`, `before` and `after` reference contribution IDs in the same slot. Among items with no unmet constraints, the lowest `order` (default `100`), extension priority, then ID wins. Missing references are ignored. A cycle rejects the incoming extension's UI contributions.

---

### ⚙️ Settings

Global system configuration.

**API Key Concurrency:**

Set **Max Concurrency** when creating or editing an API key in Settings. The `max_concurrency` field accepts non-negative integers; `0`, an empty form input, or an omitted field means unlimited. Existing keys and older backups default to `0` automatically.

The limit is per key ID and per Octopus process, shared across all forwarding endpoints and models—not across replicas. Excess requests wait FIFO on their existing HTTP connections without a 429 response or a separate queue timeout; client cancellation and existing connection/proxy deadlines still apply. Streaming requests hold a slot until the stream ends, and retries keep the same slot. Key login/stats and `/v1/models` do not queue.

Changes take effect immediately: increasing the limit or setting it to `0` admits waiting requests; decreasing it does not cancel requests already admitted. Disabling or deleting a key, or changing its expiry to the past, rejects its waiting requests with 401. Natural expiry is checked when waiters wake, and model permissions are checked again before forwarding.

**Statistics Save Interval (minutes):**

Since the program handles numerous statistics, writing to the database on every request would impact read/write performance. The program uses this strategy:

- Statistics are first stored in **memory**
- Periodically **batch-written** to the database at the configured interval

> ⚠️ **Important**: When exiting the program, use proper shutdown methods (like `Ctrl+C` or sending `SIGTERM` signal) to ensure in-memory statistics are correctly written to the database. **Do NOT use `kill -9` or other forced termination methods**, as this may result in statistics data loss.

---

## 🔌 Client Integration

### OpenAI SDK

```python
from openai import OpenAI
import os

client = OpenAI(   
    base_url="http://127.0.0.1:8080/v1",   
    api_key="sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg", 
)
completion = client.chat.completions.create(
    model="octopus-openai",  # Use the correct group name
    messages = [
        {"role": "user", "content": "Hello"},
    ],
)
print(completion.choices[0].message.content)
```

### Claude Code

Edit `~/.claude/settings.json`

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

Edit `~/.codex/config.toml`

```toml
model = "octopus-codex" # Use the correct group name

model_provider = "octopus"

[model_providers.octopus]
name = "octopus"
base_url = "http://127.0.0.1:8080/v1"
```

Edit `~/.codex/auth.json`

```json
{
  "OPENAI_API_KEY": "sk-octopus-P48ROljwJmWBYVARjwQM8Nkiezlg7WOrXXOWDYY8TI5p9Mzg"
}
```

---

## 🤝 Acknowledgments

- 🙏 [looplj/axonhub](https://github.com/looplj/axonhub) - The LLM API adaptation module in this project is directly derived from this repository
- 📊 [sst/models.dev](https://github.com/sst/models.dev) - AI model database providing model pricing data
- 🇨🇳 [AtomGit](https://atomgit.com/bestruirui/octopus) - China-based code hosting
