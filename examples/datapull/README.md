# Data pull with budgets (demo D6)

[`pull.arv`](pull.arv) pages through every tag of `cli/cli` on the GitHub API. It keeps the release tags (`vMAJOR.MINOR.PATCH`, no `-rc`) and writes them to `examples/datapull/out/releases.csv`. It is 31 lines of code, plus comments.

What it shows:

- **The token is a secret.** `secret_env("GITHUB_TOKEN")` reads it under the `env` grant, and `"Bearer " + token` is a secret too. Its text goes to GitHub in the `Authorization` header and nowhere else:
  - `puts`, `json`, `write_file`, string builtins and model prompts refuse it;
  - the log holds only its SHA-256.
- **Paging with `for` and `break`.** The loop stops at the first empty page, 20 pages at most, and `break` keeps the pages read so far.
- **A memory and time budget.** The pull runs in `scope (alloc_mb: 32, timeout_ms: 60000)`, so a repository with far more tags than expected stops the run instead of filling the machine.
- **`parse_json`, `http` with headers, `map`, `filter`, `reduce`, `join` and string escapes**, all from Phase 10.

## Run it

From the repository root, after `make build`:

```bash
bin/arv check examples/datapull/pull.arv
# --allow fs_write=examples/datapull/out/releases.csv
# --allow env=GITHUB_TOKEN
# # http at 23:13: host not statically known

GITHUB_TOKEN=$(gh auth token) bin/arv run --manifest examples/datapull/pull.arv
# wrote examples/datapull/out/releases.csv: 214 releases of cli/cli
# newest: v2.106.1
```

`arv check` can't know the host, because the URL is built with the page number (`str(n)`). The header grants `net=api.github.com` by hand, and `--manifest` grants exactly the header's lines, so the run can reach that host and no other.

Without the `env` grant, the token is never read:

```bash
GITHUB_TOKEN=... bin/arv run examples/datapull/pull.arv
# error: capability denied: env("GITHUB_TOKEN") in task root (holds: []) (at examples/datapull/pull.arv:18:13)
```

With one MiB for the whole run, it stops on the budget:

```bash
GITHUB_TOKEN=... bin/arv run --manifest --alloc-mb 1 examples/datapull/pull.arv
# error: budget exceeded: alloc (limit 1048576 bytes) (at examples/datapull/pull.arv:52:16)
```

## Replay the shipped log

[`run.jsonl`](run.jsonl) is a live run from 2026-12-06: three pages of 100, 100 and 14 tags, then an empty page. The replay needs no token and no network:

```bash
bin/arv run --replay examples/datapull/run.jsonl examples/datapull/pull.arv
```

In the log, each request's `Authorization` header is `{"secret":"sha256:..."}`, never the token. [`record.sh`](record.sh) records a new log. It checks that the token isn't in the log or the output before it keeps them.

## Tests

`e2e/examples_datapull_test.go` serves pages of tags from a local GitHub that answers only the right token. It checks:

- the CSV, and that the token is not in stdout, stderr or the log, while the server received it;
- a replay with the server stopped and no token set;
- a wrong token: the error names the 401, not the token;
- no `env` grant: denied before any request;
- a repository with 20 full pages under `--alloc-mb 1`: stopped on the budget;
- the shipped log replays.
