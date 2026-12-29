# Octopus

English · [简体中文](README_zh.md)

Octopus is a self-hosted LLM gateway. Give clients one model name and route requests across multiple providers and keys. The web console manages routing, usage, pricing, logs and extensions.

It accepts OpenAI Chat Completions, Responses, Embeddings and Images requests, as well as Anthropic Messages. The gateway translates between supported chat protocols.

- **Routing:** Choose round robin, random, failover, weighted or lowest-multiplier-first routing, with session affinity and multiple keys per channel.
- **Pricing:** Estimate costs by channel, context length and time of day before saving a rule.
- **Diagnostics:** Inspect individual upstream attempts in live logs and track usage and retries over time.
- **Extensions:** Filter channels with routing rules or add request rewrites, quotas and console pages.

<details>
<summary>Preview the desktop and mobile dashboards (sample data)</summary>

<p align="center">
  <img src="docs/screenshots/dashboard-en.png" width="69%" alt="Desktop dashboard showing usage, channel health, recent requests and annual activity">
  <img src="docs/screenshots/mobile-en.png" width="27%" alt="Mobile dashboard in dark mode showing gateway status and hourly usage">
</p>

</details>

## Start the gateway

**Docker** (Bash):

```bash
docker run -d --name octopus -p 127.0.0.1:20001:8080 \
  -v "$(pwd)/data:/app/data" mukmiuikong/octopus:latest
```

If you have the [Compose file](docker-compose.yaml), run `docker compose up -d` from the repository root instead. Both options store data in `./data` and expose the console at <http://127.0.0.1:20001>. The `latest` tag follows `dev`; [pin an image](docs/guide.en.md#operate-and-recover) for repeatable deployments.

**Binary:** [Download the archive for your platform](https://github.com/MUKAPP/octopus/releases/tag/octopus-binaries), extract it to a writable directory and run `OCTOPUS_SERVER_HOST=127.0.0.1 ./octopus start` ([Windows instructions](docs/guide.en.md#start-and-configure-the-gateway)). Open <http://127.0.0.1:8080> and use port `8080` in the example below.

On a fresh database, sign in with `admin` / `admin` and **change the password immediately**.

## Send your first request

1. Add a **channel** with a chat protocol, provider base URL, key and upstream chat model. Enable the channel and its key.
2. Create a **group** named `demo` and add that channel and model. Clients use the group name as `model`.
3. In **Settings**, create an Octopus API key with access to `demo`. Set `OCTOPUS_API_KEY` in your shell to this key, not the provider key.

This Bash example sends a real request and may incur provider charges.

```bash
curl http://127.0.0.1:20001/v1/chat/completions \
  -H "Authorization: Bearer $OCTOPUS_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"demo","messages":[{"role":"user","content":"Hello"}]}'
```

Look for the reply in `choices[0].message.content`. If the request fails, [check the error message](docs/guide.en.md#troubleshoot-a-request).

[Deployment, client setup and maintenance](docs/guide.en.md) · [Extension development (中文)](docs/extensions/README.md) · [Contributing](CONTRIBUTING.md) · [AGPL-3.0](LICENSE)

This fork of [bestruirui/octopus](https://github.com/bestruirui/octopus) uses [AxonHub](https://github.com/looplj/axonhub) for protocol adapters and [models.dev](https://models.dev) for model prices.
