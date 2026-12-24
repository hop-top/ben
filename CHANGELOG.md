# Changelog

All notable changes to this project will be documented in this file.

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
Versioning: [Semantic Versioning](https://semver.org/spec/v2.0.0.html)

---

## [0.2.0-alpha.2](https://github.com/hop-top/ben/compare/ben/v0.2.0-alpha.1...ben/v0.2.0-alpha.2) (2026-12-24)


### ⚠ BREAKING CHANGES

* **cli:** process exits 2/3/4 instead of 1 for structured errors
* **privacy:** metadata.host absent from results unless --record-host
* **adapter:** eva adapter model maps to --model, not --target

### Features

* **adapter:** add skill-prompt adapter, (model x skill-state) matrix ([2ae9efd](https://github.com/hop-top/ben/commit/2ae9efd6360808c8eeb6c944eb5524cd65205f86))
* **adapter:** ben-adapter-ibr wrapper ([f535d79](https://github.com/hop-top/ben/commit/f535d79f6970c14cb64bbfec2c7465d91772a3a3))
* **adapter:** eva target/provider/base_url/api_key_env/plugin config ([4b71325](https://github.com/hop-top/ben/commit/4b71325cce2823376d725b4543bbe256397dbb10))
* **adapter:** pass eva --plugin ([f77cd29](https://github.com/hop-top/ben/commit/f77cd296103cf7ae281362dde583cfa15fdc4afc))
* **adapter:** warn on eva categories skipped unrequested ([c063353](https://github.com/hop-top/ben/commit/c063353365e55040aa32cde4417712e77374520a))
* **bench:** ibr vs playwright suite + metric directions ([166682a](https://github.com/hop-top/ben/commit/166682acc4a912fcd6f1c84e5d3ecf94f59b09aa))
* **compare:** gate on candidate intersection; warn on dropped ([453bde1](https://github.com/hop-top/ben/commit/453bde1cf388daa8b846cfdd1d5d101948c19f04))
* **eva:** per-category accuracy metrics ([58afd30](https://github.com/hop-top/ben/commit/58afd3092ebe4fa27dd917d4eed65a35b66ce767))
* **eva:** prose-assertion mode; run skill-eval cells ([a845a31](https://github.com/hop-top/ben/commit/a845a31f56250f1431fd33bb526ff11bf8d65a28))
* **examples:** ibr github issues benchmark harness ([4e2d004](https://github.com/hop-top/ben/commit/4e2d0047b9467962fe6e651de574a61eee4e3eca))
* **examples:** playwright github issues multi-page benchmark baseline ([a61b0ee](https://github.com/hop-top/ben/commit/a61b0ee232658e5406e102b4082a5159217bce04))
* **ibr:** --max-misses call cap for harness runs ([0de7957](https://github.com/hop-top/ben/commit/0de79579f7a9f54a3424011cc4241390ff4df1df))
* **ibr:** opt-in --value-attrs setting, run config metadata ([ad82345](https://github.com/hop-top/ben/commit/ad82345ba9b58f81fe232a75d65c641c5d215d80))
* **ibr:** plan stats metrics, all-calls cap, launch timeout ([1c2474a](https://github.com/hop-top/ben/commit/1c2474adb10df2257423fdcc99ee5eb094c9e978))
* **ibr:** report map_skipped reasons in result ([7a8510d](https://github.com/hop-top/ben/commit/7a8510d5a269ea44b4ecd4605a227b1ca58d5098))
* **llm:** provider-agnostic streaming endpoints ([6df0a48](https://github.com/hop-top/ben/commit/6df0a48604dac71b1e9d379c74f8c192a35d6515))
* **metrics:** cpu/memory metrics, direct exec, scorer direction ([39e4dad](https://github.com/hop-top/ben/commit/39e4dad72131703ed56cd333606089cab93b2507))
* repetitions, regression gate, runnable shipped suites ([e1a0ae2](https://github.com/hop-top/ben/commit/e1a0ae2c2de5f4433edd5bf570758a68e91bb14a))
* **report:** evals.lock.json canonical sibling output ([7a5b5fa](https://github.com/hop-top/ben/commit/7a5b5fa6ab84bdbd7417f5defda3f483675ae05a))
* **report:** EVALUATIONS.md reporter for skill-eval runs ([f26b8b9](https://github.com/hop-top/ben/commit/f26b8b99d40eb0be7f3a3f1eacae1af952bdf95c))
* **run:** --candidate subset filter for suites ([85a7d26](https://github.com/hop-top/ben/commit/85a7d262309bbdba3ac796229c87fec4cba837ea))
* **run:** --fail-on regression gate; compare --baseline ([75f9bc8](https://github.com/hop-top/ben/commit/75f9bc8b7fbd04a5f32a4143b01c1ff81e5aa46b))
* **run:** add --order rank|suite ([659542a](https://github.com/hop-top/ben/commit/659542a4f3a4042be79c73583935ff3a8ed93dd5))
* **skilleval:** aggregate repeats in report and lock ([ea984f7](https://github.com/hop-top/ben/commit/ea984f776fe62dd07968436e0d7a879172908b10))
* **skilleval:** exclude skipped assertions from accuracy ([bf4dab3](https://github.com/hop-top/ben/commit/bf4dab37ed48df0c47c389f798a096bca2f51995))
* **skilleval:** inject eval files into prompt ([643188b](https://github.com/hop-top/ben/commit/643188b1a6435938b644b36822f34c598f56136b))
* **spec:** add kind: skill-eval suite kind and validator ([ad1fc10](https://github.com/hop-top/ben/commit/ad1fc10ad25db3c673270e8584193dbcebb4e5ef))
* **spec:** load cc-skills evals.json via evals_file ([923a36f](https://github.com/hop-top/ben/commit/923a36f74a0b0a780eadfa41acc40d6a39922978))
* **spec:** per-candidate env and clear_env ([98e7069](https://github.com/hop-top/ben/commit/98e7069141de31a52dd25bca5d239fe009f65028))
* **suites:** add conventional-commit skill-eval example ([e0d3372](https://github.com/hop-top/ben/commit/e0d3372a3c06ffeb26d341c46dccfda9d34845f1))
* **suites:** use claude-haiku-5-5 in conventional-commit example ([396d14a](https://github.com/hop-top/ben/commit/396d14a8a9043ec256e342488d7361d26c27477b))


### Bug Fixes

* **adapter:** do not score eva runs stopped early ([399f983](https://github.com/hop-top/ben/commit/399f983d482666b7f178170dbead1d38e0f98a32))
* **adapter:** explicit per-GOOS ru_maxrss units ([dde0c03](https://github.com/hop-top/ben/commit/dde0c037fdbdc6208d193d794b4a6b53dc9b4453))
* **adapter:** measure child max_rss via re-exec shim on linux ([b5624ac](https://github.com/hop-top/ben/commit/b5624ac35822bb703c954fb3b5b26d5f8617f686))
* **adapter:** read text blocks only from anthropic responses ([65a0d32](https://github.com/hop-top/ben/commit/65a0d32002b69627d1c198fb197324bb29b4375e))
* **adapter:** trim only exe text in linux spawn shim ([b0949b9](https://github.com/hop-top/ben/commit/b0949b93816d872a83e9c404ca6d867694550af6))
* **cli:** exit 2 on usage errors ([26ae431](https://github.com/hop-top/ben/commit/26ae431f5cb7d2c52ee938cbf5f304addb537de8))
* **cli:** exit with error family code ([df2d232](https://github.com/hop-top/ben/commit/df2d232f989ff0a03fc4aba7123acf7fe0d841e0))
* **cli:** keep command help free of work references ([91abdb0](https://github.com/hop-top/ben/commit/91abdb04a257fc8333a88e3e6c459bebaaba6341))
* **cli:** reject extra positionals on no-arg leaves ([fed9259](https://github.com/hop-top/ben/commit/fed9259088ef6b71c09de9b6d59985189bfa6c7f))
* **compare:** null run_a/run_b/delta for one-sided metric ([2c4e517](https://github.com/hop-top/ben/commit/2c4e517a162be0db81612ad6cc0c158324f66068))
* **eva:** accuracy counts cases, not evaluator results ([7714f6c](https://github.com/hop-top/ben/commit/7714f6c212a1ee4b9c21b099d2d87278df562f09))
* **ibr:** kill hung ibr invocations after timeout ([8dd8786](https://github.com/hop-top/ben/commit/8dd8786196ffd31280b45c6a4e9b15e7648abcd6))
* **privacy:** omit hostname from result metadata by default ([f7718f1](https://github.com/hop-top/ben/commit/f7718f1df94fedc5c9818ef793b1755001c6454f))
* **registry:** emit result document on push and pull ([ce7df13](https://github.com/hop-top/ben/commit/ce7df13897f804793310df48a1d50b5471b6fd6d))
* **report:** render missing scored metric as - not 0 ([4e91e17](https://github.com/hop-top/ben/commit/4e91e17362632be01bef7057ba890f73fd0c4a2e))
* **run:** always emit effective warmup and repeat ([2098ea4](https://github.com/hop-top/ben/commit/2098ea4da3f9b8f8b7c1587b4d5b74a58af29aca))
* **run:** dry-run plan reflects repeat, warmup, aggregate ([1cd0fd0](https://github.com/hop-top/ben/commit/1cd0fd064ff238807fd6d62ffc5f2c9937fd88d5))
* **run:** pass task.prompt to candidates ([ac8b76b](https://github.com/hop-top/ben/commit/ac8b76b5c88834ea7acbb42631d26dbb7a7f62b5))
* **run:** register reporter plugins as output formats ([80196ab](https://github.com/hop-top/ben/commit/80196ab4edc6025f3b495804f0a5df16cf98581b))
* **scorer:** rank candidates missing a weighted metric last ([adac192](https://github.com/hop-top/ben/commit/adac192a5764c0820947db057c6844104c48d9df))
* **skilleval:** count eva judge errors as skips ([5677954](https://github.com/hop-top/ben/commit/567795474fbf4136fbcba29fd87b5e56a51d33d2))
* **spec:** drop schema version arg; kit owns manifest schema_version ([045f8f1](https://github.com/hop-top/ben/commit/045f8f1666749d38fdc70aa4a72ba443eef7164c))
* **spec:** expand input placeholders in one pass ([dee5c72](https://github.com/hop-top/ben/commit/dee5c72171945bfe63c42a8c9f2a4b7149a04bfe))
* **spec:** hint on unquoted colon in yaml value ([5e0cf46](https://github.com/hop-top/ben/commit/5e0cf460c310d206beb157c0e7ba23247c5df5be))
* **version:** single version source for --version and ben_version ([9633f8d](https://github.com/hop-top/ben/commit/9633f8d05dc76160d8a489c9e169a4a4ad5e9126))

## [0.2.0-alpha.1](https://github.com/hop-top/ben/compare/ben/v0.2.0-alpha.0...ben/v0.2.0-alpha.1) (2026-05-20)


### ⚠ BREAKING CHANGES

* **cli:** 'ben query' is removed; callers must use 'ben list'. Suite/registry subcommands and other top-level commands keep their existing names.

### Features

* ben suite list/show commands ([b725426](https://github.com/hop-top/ben/commit/b725426385419260c7ec06c12137779f4d705b90))
* ben v0.1.0 — benchmarking CLI (all 5 phases) ([69642cb](https://github.com/hop-top/ben/commit/69642cb96a84d189a6133f9e4324f1cd29b83a14))
* binary plugin discovery and stdio protocol ([2f9c8c1](https://github.com/hop-top/ben/commit/2f9c8c1e1f7e6e47c25f226cc716abf6925bd5ed))
* **cli:** expose 'ben spec' capability manifest via toolspec/cli ([909e2a2](https://github.com/hop-top/ben/commit/909e2a2001211a49e684bccdfd4505e373dbf0f2))
* **cli:** wire --dry-run on write leaves with structured Plan output ([14d607b](https://github.com/hop-top/ben/commit/14d607bf0cefdee903b16ad91339c6d0650d60af))
* eva adapter ([ec2dfeb](https://github.com/hop-top/ben/commit/ec2dfeb7faa303ab3358b43b1666311386b2f0c8))
* eva benchmark suite specs (MMLU, GSM8K, HellaSwag) ([ac7c544](https://github.com/hop-top/ben/commit/ac7c5444803c862010839c290789aad395aedf29))
* LLM adapter (Anthropic + OpenAI via net/http) ([0cf2a54](https://github.com/hop-top/ben/commit/0cf2a546308d29ec34f3138f5e20ee6972fc82c1))
* LLM metrics (tokens, cost_usd), llm_judge, config plugin loader ([905ae35](https://github.com/hop-top/ben/commit/905ae35b0aaa46469d3b4282c93b5ea72ef53c97))
* local registry index in SQLite ([025d0c6](https://github.com/hop-top/ben/commit/025d0c6103fd225913ca90b50c8399d0f6865050))
* output_lines metric, llm_judge plugin, nullable winner/score/rank ([8f52556](https://github.com/hop-top/ben/commit/8f52556eafacf7f36119d7e7c1f49b48ddbd1c90))
* **output:** adopt kit logging, structured errors, and hint registry ([8a2f306](https://github.com/hop-top/ben/commit/8a2f306da4c46a186b72812d0246331b28c9695e))
* registry push/pull commands and HTTP client ([e08c345](https://github.com/hop-top/ben/commit/e08c345fbcbd95f6e34b25d35be739b0bc90a9e0))
* reporters, run/compare/query commands, e2e tests ([cd9850e](https://github.com/hop-top/ben/commit/cd9850ea926e77512bd2f624e515cb10d95bae3c))
* run type and SQLite storage via kit/sqlstore ([17358ed](https://github.com/hop-top/ben/commit/17358ed16793678c2dcf49047ceae4e8f5325764))
* spec loader, CLI adapter, built-in metrics, scorers ([f5c82a9](https://github.com/hop-top/ben/commit/f5c82a95437f43fd096f4ce947bf40e6f3bb941e))


### Bug Fixes

* go.work at hops/ level for gopls workspace; fix yaml import ([5d78b82](https://github.com/hop-top/ben/commit/5d78b8263e865846140cce7653522372bdf5c5e6))
* lint — CutPrefix, SplitSeq, maps.Copy; viper to direct dep ([4717c14](https://github.com/hop-top/ben/commit/4717c1436f8e6e6e3a3105eb71b0a6ded61b7809))
* remove duplicate metrics blank import in run.go ([08aee56](https://github.com/hop-top/ben/commit/08aee56bbea0aa166aabd1d6606fc862d417e319))
* remove unused io/fs import in suite.go ([7c3e124](https://github.com/hop-top/ben/commit/7c3e1242c6a033f71a21722055e3b41cd53fbb9b))
* **run:** pass through plugin-supplied custom metrics ([d696bf1](https://github.com/hop-top/ben/commit/d696bf1856248c6d4a932a3b0399628176b1ea43))


### Code Refactoring

* **cli:** align command surface with kit conventions ([b4a95ef](https://github.com/hop-top/ben/commit/b4a95ef99ebfe412e79e002b4f68fad7d0e3a515))

## [Unreleased]

### Fixed

- `weighted:` scorer ranked the highest normalised value first even for
  lower-is-better metrics, so the slowest candidate won on `latency_ms`.
  Metrics now declare a direction (lower/higher); `single:` and `weighted:`
  both honour it. Plugin metrics default to higher-is-better and can declare
  `direction: lower` (config) or `"directions"` (binary adapter response)

### Changed

- `latency_ms` is fractional milliseconds (ns-precision wall time) instead of
  whole ms, so sub-ms tools are measurable. Metric name unchanged;
  `adapter.Result.Duration` carries the precise value, `DurationMs` stays

### Added

- `cpu_user_ms`, `cpu_sys_ms`, `cpu_ms`, `max_rss_kb` built-in metrics from
  the child's rusage (cli adapter); `max_rss_kb` normalised to KiB across
  linux/darwin; omitted when unmeasured (e.g. `max_rss_kb` on Windows).
  Binary adapters may report the same fields in their JSON response
- Repetition extras on top of `--repeat`: suite `repeat`, `warmup`,
  `aggregate` (mean|median|p95) keys and `--warmup`, `--aggregate` flags;
  `metric_stats` gain `median` and `p95`; per-candidate `prepare:` (untimed,
  before every run) and `input_file:` (stdin) for the cli adapter; table shows
  value±stddev. Regression gate default directions follow the metric registry
  (cpu, memory, tokens too)
- cli candidate `args: [...]` runs the program directly without a shell
- `single:<metric>` ranks candidates missing the metric last
- `ben list` — replaces `ben query`; lists recent runs from local storage
- `ben show <run-id>` — fetch a single run by id
- `ben config path` / `ben config paths` — inspect config file precedence
  chain (project → user → system) provided by kit/console/cli/config
  (conventions §7.4)
- `ben spec` / `ben spec --version` — emit machine-readable capability
  manifest per kit conventions §13; agents use this for compatibility
  negotiation before issuing other commands
- `--dry-run` on `run`, `registry push`, `registry pull` — emits a
  structured Plan describing intended effects without applying them
- Side-effect (`kit/side-effect`) and idempotency (`kit/idempotent`)
  annotations on every one of the 11 leaf commands per conventions
  §3.5 (read|write|destructive|interactive) and §8.5
  (yes|no|conditional); available via `ben spec`. Trip-wire test at
  `tests/unit/conventions_test.go` enforces both invariants
- `--confirm`, `--max-ops`, `--policy` global flags wired by kit for
  agent-driven invocations (delegation safety, conventions §8.6).
  Policies load from `$XDG_CONFIG_HOME/ben/policies/<name>.yaml` via
  `cli.WithPolicy(cli.DefaultPolicyLoader("ben"))`
- Group taxonomy in `--help`: EXECUTE, RESULTS, CATALOG, REGISTRY;
  MANAGEMENT (config, spec, completion) auto-hidden
- Hints after successful commands (silenced by `--no-hints` or
  non-TTY)
- Structured JSON error envelope under `--format json|yaml`
  (conventions §6.4): `{error: {code, message, suggested_fix,
  alternatives, exit_code}}`. Ben-specific codes
  `BEN_NO_RUN` / `BEN_NO_SUITE` (exit 3 NOT_FOUND family) live in
  `internal/clierr` alongside kit's generic codes
- JSONL progress events on stderr for `ben run` (conventions §6.5):
  five phases `load_spec`, `run_candidate`, `score`, `persist`,
  `report`. Render selection via `--quiet` / `--progress-format` /
  `--format json` (auto-JSONL) / human default
- `_meta` provenance envelope on `ben list` + `ben show` JSON/YAML
  output (conventions §6.6): `{data: ..., _meta: {source,
  fetched_at, method}}`. Source `ben.local-store`,
  method `sqlite_query`. Table output unchanged
- Config layering chain finalized — user
  `$XDG_CONFIG_HOME/ben/config.yaml`, system `/etc/ben/config.yaml`,
  and a caller-context-aware project layer driven by `KIT_INVOKED_AS`
  (kit v0.4.0-alpha.3+, surfaced via `root.InvokedAs()`):
  `./.ben/config.yaml` standalone, `./.hop/ben.yaml` under hop
  umbrella, `./.tlc/ben.yaml` under tlc workspace. Only one
  project-layer entry wins per invocation (kit constraint).
  `ben config paths --format json` reports the active chain;
  `-c <path>` overrides discovery entirely
- Release pipeline: adopted `hop-top/.github` reusable workflows —
  `release-please.yml` (App-token mint via
  `actions/create-github-app-token@v1`), `publish.yml` calling
  `publish-on-tag.yml@v0`, `goreleaser-on-tag.yml@v0` paired with
  `.goreleaser.yaml`. Tag shape `ben/v<version>` (enforced via
  `tag-separator: /` in release-please-config). Prerelease channel
  seeded at `0.2.0-alpha.0` in `.github/.release-please-manifest.json`.
  Manual web-side steps tracked in `.github/RELEASE-BOOTSTRAP.md`
- `var version = "dev"` at `cmd/ben/main.go` package scope; goreleaser
  injects the release tag via `-X main.version=<tag>` ldflag

### Changed

**BREAKING**

- `ben query` removed; callers must use `ben list` (no deprecation
  alias). `--suite` and `--last` flags are unchanged.
- Registry push/pull completion messages move from stdout to stderr
  (via slog) so `--format json` pipelines stay clean.
- Errors for missing runs/suites and missing `registry.url` now use
  structured exit codes (3 NOT_FOUND, 2 USAGE) instead of generic 1.
- Kit upgrade: imports moved from `hop.top/kit/<pkg>` to
  `hop.top/kit/go/<area>/<pkg>` (kit's March 2026 restructure).
- `hop.top/kit` dependency pinned to `kit/v0.4.0-alpha.3`; the
  local `replace` directive in `go.mod` is removed. Local development
  against unreleased kit revisions uses a commented-out `replace`
  example in `go.mod`.
- `schemaVersion` bumped `1.0` → `1.1` (additive per conventions
  §13.2 MINOR rule — progress events, `_meta` envelope, policy flags;
  no commands or fields removed).

### Fixed

- Plugin-supplied custom metrics are now passed through to the
  candidate result instead of being rejected by metric validation.

---

## [0.1.0] - 2026-03-28

### Added

**CLI**
- `ben run` — run benchmark suite from YAML spec file or inline flags
- `ben run --task / --candidates / --metric / --scorer / --input` — inline mode
- `ben compare <run-a> <run-b>` — diff two historical runs
- `ben query --suite --last` — query runs from local storage
- `ben suite list` / `ben suite show <name>` — browse known suites
- `ben registry push <run-id>` / `ben registry pull` — share runs via registry
- Global flags: `--format json|yaml|table`, `--quiet`, `--config`

**Adapters**
- `cli` adapter — spawns shell commands; captures stdout, stderr, exit code, latency
- `llm` adapter — calls LLM APIs; captures tokens, cost, model output
- `eva` adapter — wraps `eva run` as a ben candidate for standard eval suites

**Metrics**
- `latency_ms` — wall-clock execution time
- `exit_code` — process exit code (cli adapter)
- `output_size` — byte length of stdout
- `tokens` — total tokens consumed (llm adapter)
- `cost_usd` — estimated USD cost (llm adapter)
- `quality_score` — 0–1 LLM judge metric (config-declared plugin)

**Scorers**
- `single:<metric>` — rank by a single metric
- `weighted:<m>=<w>,...` — weighted sum across multiple metrics
- `raw` — no ranking; emit metrics only

**Reporters**
- `table` reporter — human-readable terminal table (default)
- `json` reporter — machine-readable JSON to stdout
- `yaml` reporter — YAML output

**Plugin system**
- Binary plugin discovery: `ben-adapter-*` and `ben-reporter-*` on PATH auto-detected
- Stdio JSON protocol for adapter and reporter plugins
- Config-declared metric plugins (`llm_judge` type) via `plugins.metrics` in `ben.yaml`

**Storage**
- SQLite-backed run store with JSON run files
- Global store: `~/.local/share/ben/`
- Project-local store: `.ben/` (auto-detected; takes priority over global)
- Run indexing for fast `ben query` lookups

**Spec format**
- YAML suite spec: `name`, `description`, `version`, `task`, `candidates`, `metrics`,
  `scorer`, `registry`
- Template interpolation in `cmd` fields: `{{input.<key>}}`

**Agent interface**
- `--format json` guarantees valid JSON to stdout; all diagnostics to stderr
- `--quiet` suppresses stderr for clean pipeline use
- Exit code contract: `0` = successful run; `1` = ben error
- `winner` field in JSON output as primary agent decision signal

[0.1.0]: https://github.com/ideacrafterslabs/ben/releases/tag/v0.1.0
