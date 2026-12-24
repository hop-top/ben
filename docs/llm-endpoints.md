# LLM endpoints (`adapter: llm`)

One suite can benchmark local servers (mlx_lm.server, Ollama, vLLM,
llama.cpp, colibri) against cloud APIs. Each `llm` candidate names its
endpoint; the provider selects the wire protocol.

## Candidate fields

```yaml
- name: mlx-qwen3
  adapter: llm
  endpoint:
    provider: openai | anthropic     # required when endpoint is set
    base_url: http://localhost:12000/v1
    model: any-model-id              # optional; else candidate model, else name
    api_key_env: MY_KEY_ENV          # optional; name of env var, never the key
  max_tokens: 4096                   # default 4096
  temperature: 0.2                   # default: server default (omitted)
  top_p: 0.9                         # default: server default (omitted)
  timeout: 10m                       # Go duration; default 120s
```

All fields are additive. A candidate with only `model: claude-*` / `gpt-*`
(no `endpoint`) keeps working: the provider is guessed from the prefix and
the public cloud URL plus `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` are used.
A model with another name and no `endpoint` is an error.

Rules:

- Prompt: `cmd` when set (may use `{{input.<key>}}`), else `task.input.prompt`,
  else `task.prompt`. An empty prompt fails the candidate; nothing is sent.
- `provider` is explicit and wins over any model-name prefix.
- URL: `openai` posts to `{base_url}/chat/completions` (base_url normally
  ends in `/v1`). `anthropic` posts to `{base_url}/v1/messages`, or
  `{base_url}/messages` when base_url already ends in `/v1`.
- Empty `base_url` = the provider's public cloud URL.
- Credentials: `api_key_env` set => that env var must be non-empty. Empty
  `api_key_env` with empty `base_url` => the provider's default env var.
  Empty `api_key_env` with a custom `base_url` => no auth header (local
  servers).
- `timeout` bounds the whole request, including reading the stream.
- `temperature: 0` is sent (explicit zero differs from absent).
- Reasoning models: `max_tokens` also bounds the thinking tokens; raise it.

## Providers

| provider    | request                                      | reasoning counted from                       |
|-------------|----------------------------------------------|----------------------------------------------|
| `openai`    | `stream: true`, `stream_options.include_usage` | `delta.reasoning_content`, `delta.reasoning` |
| `anthropic` | `stream: true`, `x-api-key`, `anthropic-version: 2023-06-01` | `thinking_delta` |

Servers that ignore `stream` and return one JSON body still work; streaming
timing metrics are then absent.

Adding a provider: implement `llmProvider` (`internal/adapter/llm.go`) in a
new file and register it in `llmProviders`.

## Output and metrics

`Output` is the answer text only; reasoning/thinking is excluded, so graders
see the answer.

| metric              | meaning                                                         | better |
|---------------------|-----------------------------------------------------------------|--------|
| `ttft_ms`           | request start to first token of any kind (reasoning or answer)  | lower  |
| `ttfa_ms`           | request start to first answer token                             | lower  |
| `latency_ms`        | total request time                                              | lower  |
| `completion_tokens` | server-reported usage; else counted deltas (estimate)           | lower  |
| `tokens_per_s`      | `completion_tokens / (latency - ttft)`                          | higher |
| `tokens`, `cost_usd`| unchanged (input + output tokens; priced models only)          | lower  |

When the server reports no usage, `completion_tokens` is the number of
non-empty deltas (about one token each, reasoning included) and the run's
`completion_tokens_estimated` metadata is `true`. Unmeasured metrics are
omitted, never 0. `cost_usd` is 0 for models not in the pricing table
(all local models).

## Example

[examples/llm-endpoints.yaml](examples/llm-endpoints.yaml): two OpenAI-compatible
local endpoints and one Anthropic endpoint.

## Toolchain note

`go.mod` pins `go 1.26.1`; no `mise.toml` pins a Go version in this repo, so
mise uses the global one. When `ben --help` fails under a newer mise Go, run
`MISE_GO_VERSION=1.26.1 mise exec -- go run ./cmd/ben --help`. A bare
`go build` inside a worktree can also fail on a `go.work` that lists a missing
module path; use `GOWORK=off`.

## Removed limitations

Previously: models other than `claude*`/`gpt*` were rejected, base URLs were
fixed, `max_tokens` was fixed at 4096, nothing streamed, and the timeout was a
fixed 120s. All are now configurable as above.
