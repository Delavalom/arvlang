# Triage bot (demo D5)

[`triage.arv`](triage.arv) reads the 50 newest open issues of `golang/go` from the GitHub API and asks a model to label each one: `bug`, `feature`, `docs` or `question`. Then it writes the labels to `examples/triage/out/labels.json`. It is 23 lines of code, plus comments.

What it shows:

- **The grants are in the file.** The header lists the three grants it can use, and `arv run --manifest` grants exactly those. Before it runs, `arv check` confirms the program needs nothing more.
- **Each label task holds the model and nothing else.** `spawn classify(issue) with [llm(model)]` gives the task no network and no files. Text in an issue can't make the bot fetch or post anything.
- **One budget for the whole run.** All the model calls share `tokens: 100000` and `usd_cents: 25`. A call that the budget can't cover is refused before it is sent.
- **Untrusted replies are checked.** A reply that isn't one of the four labels becomes `needs-triage`. The e2e test has an issue that tells the model to answer `urgent-p0`, and it comes out as `needs-triage`.
- **The run replays offline,** with no key, no model and no GitHub. That makes the log a fixture for CI.

## Run it

From the repository root, after `make build`:

```bash
bin/arv check examples/triage/triage.arv
# --allow net=api.github.com:443
# --allow fs_write=examples/triage/out/labels.json
# --allow llm=anthropic:claude-haiku-5-5

ANTHROPIC_API_KEY=... bin/arv run --manifest examples/triage/triage.arv
```

Without the grants, it stops at the first effect:

```bash
bin/arv run examples/triage/triage.arv
# error: capability denied: net("api.github.com:443") in task root (holds: []) (at examples/triage/triage.arv:21:11)
```

## Replay the shipped log

[`run.jsonl`](run.jsonl) is a recorded run from 2026-12-06. It needs no key and no network:

```bash
bin/arv run --replay examples/triage/run.jsonl examples/triage/triage.arv
# bug: 6
# feature: 0
# docs: 0
# question: 15
# needs-triage: 0
# wrote examples/triage/out/labels.json (21 issues from golang/go)
```

The API returned 50 items, and 29 of them were pull requests, which the bot skips. A replay writes no file: every effect, `write_file` included, is answered from the log.

**The model in this log is a stand-in.** There is no API key on the machine that recorded it. The answers come from [`examples/standin`](../standin) with the keyword rules in [`model.json`](model.json), so the labels are only as good as those rules. The GitHub side is real. The log holds GitHub's public answer as it was, issue text included, which is why it is about 250 KB. [`record.sh`](record.sh) records a new one; GitHub's issues change, so each recording differs.

## Tests

`e2e/examples_triage_test.go`:

- serves [`testdata/issues.json`](testdata/issues.json) as a local GitHub, with a pull request and an issue that tries to steer the model;
- records against the stand-in model and checks every label;
- replays with GitHub and the model stopped;
- replays the shipped log.

## Not yet

- Roadmap D5 calls for `arv test`, which runs a log as a test fixture. That is Phase 11. For now, the e2e test plays that role.
- The bot doesn't write labels back to GitHub. That would need a token, which should be a `secret_env` value (see [`examples/datapull`](../datapull)), and a `net` grant for the write.
