# Arv

![Arv: many jobs at once, each one gets only what you allow](brand/banner.png)

Arv is a small language for concurrent operational work: fan-out checks, data pulls, deploy steps, agent loops. The runtime, not convention, decides what the code can touch.

- **Capabilities, not ambient access.** A program can only use the network, files or environment variables the host grants with `--allow`. A spawned task holds nothing unless its parent hands it a subset.
- **Structured concurrency.** `scope { ... }` doesn't finish until every task started in it has finished. The first failure cancels the rest.
- **Budgets.** `scope (timeout_ms: 5000, tasks: 20, steps: 1000000, alloc_mb: 64) { ... }` caps time, concurrent tasks, evaluation steps and allocation. A nested scope can only shrink what encloses it.
- **Supervision and errors as values.** `scope (supervise: "collect") { ... }` keeps going when a task fails, and `scope (supervise: "restart", retries: 3) { ... }` runs a failed task again. `match` looks at an error's kind instead of crashing.
- **Agents on the same model.** `ask(model, prompt)` and `agent(model, goal, tools)` call a language model. The model is a capability (`llm("anthropic:claude-sonnet-5-5")`), each tool is one (`tool("weather")`), tokens and dollars are scope budgets, and the API key stays in the host.
- **Record, replay and resume.** `--record` logs every effect, `--replay` re-runs a log offline with the same output byte for byte, and `--resume` continues a run that was killed. See [Record, replay and resume](#record-replay-and-resume).

```arv
let check = fn(url) { http_get(url)["status"] };
let urls = ["https://api.github.com/zen", "https://api.github.com/octocat"];
let statuses = scope (tasks: 20, timeout_ms: 5000) {
  await for url in urls { spawn check(url) with [net("api.github.com")] }
};
puts(statuses);
```

```bash
make build
bin/arv run --allow net=api.github.com examples/fanout.arv
# [200, 200, 200]
```

Without the grant, the program is refused before it touches the network:

```bash
bin/arv run examples/fanout.arv
# error: spawn in task root: capability denied: net("api.github.com") (holds: []) (at examples/fanout.arv:17:27)
```

## Install

```bash
go install github.com/delavalom/arvlang/cmd/arv@latest   # the arv binary, into $GOBIN or $(go env GOPATH)/bin
```

From a checkout, `make build` writes `bin/arv`. The examples below run from the repository root.

## Grants

Pass `--allow kind=scope` once per grant.

| Kind | Scope | Example |
| --- | --- | --- |
| `net` | a host (`api.github.com`, `*.github.com`, `*` or an IP) with an optional `:port`, or a CIDR range | `--allow net=api.github.com:443`, `--allow 'net=*.github.com'`, `--allow net=10.0.0.0/8` |
| `fs_read` | a path | `--allow fs_read=data` |
| `fs_write` | a path | `--allow fs_write=out` |
| `env` | a variable name, read by `getenv` or `secret_env` | `--allow env=HOME` |
| `llm` | `provider:model`, `provider:*` or `*` | `--allow llm=anthropic:claude-sonnet-5-5` |
| `tool` | a tool name, or `*` | `--allow tool=weather` |

- **Ports.** `net=api.github.com:443` allows port 443 only; a bare host allows every port. A request names the port it reaches (the scheme's default when the URL has none), and every redirect is checked again, port included. Schemes and paths are rejected.
- **Internal addresses need an IP grant.** Every connection is checked on the address it actually reaches, after DNS. Loopback, private, link-local (including the `169.254.169.254` metadata service) and other internal addresses are refused unless an IP or CIDR grant covers them (`net=127.0.0.1`, `net=10.0.0.0/8`). A host name grant, even `*`, never reaches them, so a name that resolves, or rebinds, to an internal address is refused. `http_get` and `http` use no proxy settings from the environment. (Model calls do: their endpoint is the host's choice, not the program's.)
- **Paths are checked after symlinks are followed.** `..` is resolved after that, and grants are canonicalised, so a link or a `..` cannot step outside the granted directory. Files are then opened beneath the grant with `os.Root`, so a directory swapped for a symlink after the check cannot lead outside it either.
- **`read_file` reads regular files only,** never a file on a procfs (Linux's `/proc`, FreeBSD's `procfs` and `linprocfs`; `write_file` neither), and refuses anything over 10 MiB.
- **A task can only narrow its grants.** `spawn f(x) with [net("api.github.com")]` succeeds only if the parent already holds that capability. A denial names the task and what it holds:

```bash
# script.arv: puts(getenv("HOME"))
bin/arv run --allow env=HOME script.arv   # prints $HOME
bin/arv run script.arv                    # error: capability denied: env("HOME") in task root (holds: []) (at script.arv:1:6)
```

### Secrets

`secret_env("GITHUB_TOKEN")` reads a variable under the same `env` grant as `getenv` and returns a secret; `"Bearer " + t` is a secret too. Its text goes to one place only, a header value in `http(req)`: printing, `json`, comparing, string builtins, files, errors, host effects and model prompts all refuse it, and the log stores only its SHA-256. The full rules are in [docs/language.md](docs/language.md#secrets); [`examples/datapull`](examples/datapull) uses one.

### HTTP requests

`http({"url": u, "method": "POST", "headers": {"Authorization": t}, "body": b})` sends one request and returns `{status, body}`. `http_get(u)` is `http({"url": u})`. Both are checked the same way: the `net` grant, the dial check and every redirect. A 307 or 308 redirect that would send the body to another host is refused. `Authorization` and `Cookie` never follow a redirect to another domain. Header names and values with CR or LF are refused, and so are `Host`, `Content-Length` and hop-by-hop headers. The log records the whole request. A header value that is a secret (`secret_env`) is logged as its SHA-256, so `{"Authorization": "Bearer " + secret_env("TOKEN")}` keeps the token out of the log. A plain string header is logged as written.

## Running

```bash
bin/arv                          # REPL, no capabilities
bin/arv run [--allow kind=scope]... [--timeout 30s] [--steps N] [--tasks N] [--alloc-mb N]
            [--tokens N] [--usd-cents N] [--max-turns N] [--record|--replay|--resume LOG] [--fsync] FILE
bin/arv run --manifest [--timeout 30s] [--steps N] [--tasks N] [--alloc-mb N]
            [--tokens N] [--usd-cents N] [--max-turns N] FILE
bin/arv check FILE               # the grants FILE can need; runs nothing
bin/arv version                  # the version, the git commit and the Go toolchain
```

`arv version` prints the version, the commit the binary was built from (with `(modified)` if the tree had changes) and the Go toolchain; `make build` stamps the commit even in a git worktree.

The flags set the whole run's budget. `--timeout` defaults to 10 minutes (`0` turns it off). `--tasks` caps the tasks alive at once and defaults to 1000, so runaway spawn recursion ends in an error. `--steps` and `--alloc-mb` have no default limit. A spent budget is an error that says where the program was:

```bash
cat script.arv
# let f = fn(n) { if (n == 0) { 0 } else { f(n - 1) } };
# puts(f(5000));
bin/arv run --steps 1000 script.arv
# error: budget exceeded: steps (limit 1000) (at script.arv:1:15)
```

## Knowing the grants before running

`arv check FILE` prints the grants a program can need, without running it: one `--allow` line per grant, then a `#` line for each call whose argument it cannot know before running.

```text
$ bin/arv check examples/fanout.arv
--allow net=api.github.com
# http_get at 14:23: host not statically known
```

It looks at every call of `http_get`, `http`, `read_file`, `write_file`, `getenv`, `secret_env`, `net`, `fs_read`, `fs_write` and `env`, wherever it is, even in code that never runs. For `http`, the argument is the `url` of a hash literal. An argument is known when it is a string literal, a name bound once in the whole program by `let` to a known string, or a `+` of known strings. A builtin passed around as a value is a `#` line too. Paths print as written, relative to the working directory, as `--allow` takes them. A grant with `[`, `]`, `*` or other unusual characters prints as `$'...'` (bash, zsh and ksh read it), so it pastes as one word. What a server redirects to, and the IP grant a name that resolves to an internal address also needs, are only known when the program runs.

A program can carry its grants in a header of comments before its first line of code:

```arv
// arv:allow net=api.github.com
// arv:allow fs_write=out
```

`arv run --manifest FILE` grants exactly those lines (it can't be combined with `--allow`) and refuses to start if `arv check` finds a need outside them. `arv check` on such a file exits 1 in the same case. A `#` line doesn't stop the run: the program holds the header's grants and nothing else, so anything outside them is still denied when it is tried.

## Budgets

| Scope option | Limits | When it runs out |
| --- | --- | --- |
| `timeout_ms` | wall-clock time for the scope | the scope and its tasks are cancelled |
| `tasks` | the scope's own tasks running at once | `spawn` waits for one to finish |
| `steps` | nodes evaluated by everything under the scope | error |
| `alloc_mb` | MiB of values created under the scope: strings, arrays, hashes, closures, environments and bindings (never refunded) | error |
| `tokens` | model tokens, input and output, of every `ask` and `agent` call under the scope | the call is refused before it is sent |
| `usd_cents` | what those calls cost, in US cents, at the prices in `arv/llm/pricing.go` | the call is refused before it is sent |
| `max_turns` | model calls one `agent` may make (default 20) | error |

Option values are positive integers; an unknown or repeated option is an error. Limits nest: a scope inside `scope (steps: 1000)` can never spend more than what is left of those 1000, whatever it asks for.

## Agents

```arv
let tools = {
  "weather": fn(city) { http_get("https://api.weather.example/v1?q=" + city)["body"] },
  "notes":   fn(path) { read_file(path) }
};
let answer = scope (tokens: 50000, usd_cents: 25, timeout_ms: 60000) {
  await spawn agent("anthropic:claude-sonnet-5-5", "Should I bike to work in Lisbon today?", tools)
    with [llm("anthropic:claude-sonnet-5-5"), tool("weather"), net("api.weather.example")]
};
```

- **The model is a grant.** `ask` and `agent` need `llm(...)` for the model they name. The CLI reads `ANTHROPIC_API_KEY` and removes it from the environment before the run, so not even `--allow env=*` lets the program read it, and no file on a procfs is ever read (`/proc/self/environ` still holds the starting environment). A reply that echoes the key, even split across blocks, is refused. An fs grant that covers a file holding the key (a `.env`, a shell profile) does read it: grant narrowly. A Go host passes `Options.LLM` (`arv/llm`): its providers, with their keys; if it grants `env`, it removes the key's variable itself.
- **Each tool is a grant, and so are its effects.** The model is offered every tool in the hash; a tool's parameters are its function's, all strings. The agent above holds `tool("weather")` and not `tool("notes")`, so if the model asks for `notes` it gets the tool result `capability denied: tool("notes")` and the run goes on. `weather` runs in the agent's own task, so its `http_get` needs `net("api.weather.example")` too. A tool's error goes back to the model as an error result.
- **The model never sees your grants.** A denial that reaches a model (a prompt, a goal, a tool description or result) is cut to what was asked for: `capability denied: tool("notes")`, `capability denied: net`, `capability denied: fs_read` (no path). Task IDs are cut from tool errors.
- **Budgets are checked before each call.** A call reserves its most output (4096 tokens) plus an estimate of its input, refuses to start if `tokens` or `usd_cents` cannot cover that, and then settles to the real usage. A call that fails after it may have reached the provider (cancelled, a timeout, a network error) is charged its whole reservation; only one the API answered with a 4xx or 529 is free. `agent(model, goal, tools, descriptions)` takes an optional hash of tool descriptions.
- `examples/agent.arv` runs one end to end; the tests use a fake provider and never call the network.

## Errors and supervision

Every error has a kind:

| Kind | Comes from |
| --- | --- |
| `capability` | a missing grant, in an effect or at `spawn ... with` |
| `budget` | a scope option or `--steps`, `--timeout`, ... running out |
| `cancelled` | the task's scope was cancelled |
| `effect` | the world: connection refused, file not found, a model provider's error (`ask: anthropic: rate_limit (HTTP 429): ...`) |
| `runtime` | the program: a type error, bad arguments, division by zero |
| `user` | `error("message")` |

`match` runs one arm or the other; both are required:

```arv
match await t {
  ok(v) => v,
  err(e) => if (e["kind"] == "capability") { "denied" } else { e["message"] }
}
```

`e` is a map with `kind`, `message`, `task` (the task it arose in, such as `root/0`) and `pos` (`line:col`).

`supervise` decides what a task's failure does to its scope:

| `supervise:` | A failed task |
| --- | --- |
| `"fail_fast"` (default) | cancels the scope, its other tasks and its body; the scope fails with it. `match` can't rescue it. |
| `"collect"` | cancels nothing; `await` returns its error, to `match`. A failure nobody awaits fails the scope when it ends: `N unawaited task failures: ...`. |
| `"restart"` | runs again, as task `root/0#2`, `root/0#3`, ..., up to `retries` times (default 3), waiting `backoff_ms` (default 100) doubled each time, at most 30 s. Only the kinds in `retry_on` restart: `["effect"]` by default, `["effect", "user"]` at most. Then it fails like `fail_fast`. |

**Restart is for idempotent work:** every attempt runs the task's effects again, so a task that writes a file writes it again. Attempts share the scope's budgets; restarting refunds nothing. A spawned task sees the variables it captured as they were at `spawn`, in every attempt: a later `let` in the parent never reaches it.

## Record, replay and resume

Every effect goes through one gate that can log it: the network, files, the environment, `sleep`, `now()`, `random(n)`, `clock_ms()`, `puts`, the model calls of `ask` and `agent`, and a Go host's own effects. Which failure of a scope came first is logged too.

```bash
bin/arv run --record run.jsonl --allow net=api.github.com script.arv   # log every effect
bin/arv run --replay run.jsonl script.arv                              # nothing runs live
bin/arv run --resume run.jsonl --allow net=api.github.com script.arv   # replay, then go on live
```

`--replay` answers every effect from the log: no request, no file, no waiting, and the same output byte for byte. It takes the grants and limits from the log and prints the grants, so it needs no `--allow`, and no API key: a model's replies are in the log. A program that asks for something else stops: `replay diverged at task root/0, effect 1: the log has http_get("…/a"), the program asked for http_get("…/b")`. `--resume` continues a run that was killed. It replays each task while the log has records for it, then runs that task live and appends to the log. It needs the grants the run was recorded with. `--fsync` syncs the log after every line, so a crash loses no logged effect. A log that was edited, cut or reordered is refused (each line chains a SHA-256 of the one before). The chain is not a signature. The log can hold secrets, such as `getenv` values, file contents and plain `http` headers, so it is created with mode 0600. Values read with `secret_env` are logged as their SHA-256 only. A replay does not need them: the requests they reach are replayed too. A resumed run reads the variable again; if it no longer has the recorded value, a live request that would send it fails with kind `replay` and sends nothing.

A log is portable: paths under the directory the run was recorded in are stored relative to it, and the header holds a hash of that directory, so a log replays from any clone and does not show your home path. `--resume` runs live, so it is refused in another directory when the log holds a relative path. Logs from before this format (version 3) still replay and resume.

An agent run replays the same way. The log holds each model call (`llm_model`, `llm`), each tool's own effects, and, under a `tokens` or `usd_cents` limit, whether each call's reservation was granted (`llm_reserve`) and whether a call that used more than it reserved fit (`llm_settle`). So a replay sends nothing, needs no key, runs no tool effect, and refuses exactly the calls the recording refused, even when agents ran at once. A resume after a crash in the middle of an agent sends the call that was in flight, byte for byte, and the calls after it. The API key is never in the log.


## Host effects (embedding)

A Go program embeds Arv with `arv.Run(src, arv.Options{...})` and can add its own effects. Each effect names the capability kind it needs, and the runtime checks the calling task's grants before it calls the host's function:

```go
arv.Run(src, arv.Options{
	Caps: []runtime.Capability{{Kind: "k8s", Scope: "staging"}},
	Effects: map[string]arv.Effect{
		"k8s_apply": {Kind: "k8s", Scope: namespaceArg, Fn: applyManifest},
	},
})
```

Host effects are recorded and replayed like the built-in ones. The rules a host must follow are in [docs/embedding.md](docs/embedding.md). `go run ./examples/host -allow staging` runs one with a fake cluster.


## Examples

Each demo in [`examples/`](examples) has a README, the commands and an e2e test. Those that need a network or a model ship a recorded log that replays offline with no key. Their model is [`examples/standin`](examples/standin), a scripted stand-in for the Messages API, and each README says so.

| Folder | What it shows |
| --- | --- |
| [`uptime`](examples/uptime) | 200 URL checks, 20 at a time: 28 lines against Go's 115, at the same wall time |
| [`codemode`](examples/codemode) | A model writes Arv code; the host runs it read-only, under a budget |
| [`resume`](examples/resume) | A research agent killed with `kill -9` and resumed: no tool call or model charge is repeated |
| [`runbook`](examples/runbook) | `approve()` before each apply; an approval survives a restart |
| [`triage`](examples/triage) | Label 50 GitHub issues; each label task holds only the model |
| [`datapull`](examples/datapull) | Page through a JSON API with a secret token into a CSV |
| [`attacks`](examples/attacks) | One script per attack Arv stops, and what it cannot stop yet |

## Development

```bash
make build   # go build -o bin/arv ./cmd/arv (BIN=dir on the command line moves it)
make install # go install ./cmd/arv, into $GOBIN or $(go env GOPATH)/bin
make test    # go test -race ./...
make e2e     # black-box suite that drives the real binary
make test-walk  # the same suites on the tree-walker, the reference engine
make bench-cpu  # CPU-bound speed programs (Phase 8.4)
```

Release binaries for macOS and Linux (amd64 and arm64) are built by [goreleaser](https://goreleaser.com) from `.goreleaser.yaml`: `goreleaser build --snapshot --clean` writes them to `dist/` without publishing anything. They are built with CGO off and name their version and commit through link-time variables, which `arv version` prints.

Programs run as Go closures, compiled from the syntax tree once per run. The tree-walking interpreter they are compiled from stays as the reference: the test suite runs on both (`make test-walk`), and they must agree on every value, error, position, output, step and byte.

## Language

Literals, bindings, closures, `for` over arrays, string interpolation, the builtins and the example programs are in [docs/language.md](docs/language.md).
