# Examples D2 and D4: code mode and a runbook with approval

Lane E3 of the examples session. Two Go hosts from 04-proof-of-value.md §1, built on `main` as it
is: no new syntax, builtin or runtime change.
Code: `examples/codemode/` (`main.go`, `model.json`, `data/`, `runs/`, `record.sh`) and
`examples/runbook/` (`main.go`, `audit.go`, `runbook.arv`, `audit.jsonl`, `record.sh`).

## Design decisions

**D2, codemode**

- The model that writes the code is reached through `llm.Provider` directly (`llm.NewAnthropic` with
  `ARV_ANTHROPIC_URL`), not through Arv: the host asks once and runs the reply. The demo uses
  `examples/standin` with `model.json`; the tests start it as a process and stop it before the
  replay, so a replay that called the model would fail.
- The prompt carries the question and each data file (cut to 4 KiB). That is how the injected note
  in `data/orders.json` reaches the model. One rules file serves both scenarios, keyed on the
  question.
- The code is the first ```` ```arv ```` block of the reply, or the whole reply.
- Grants: exactly `fs_read=<data dir>`, parsed with `runtime.Parse` as `--allow` does. If
  `arv check` finds `llm=<ask model>` (one model, `-ask-model`, default
  `anthropic:claude-haiku-5-5`), the host grants it and sets `tokens=20000`, `usd_cents=25`. No
  other need is ever granted.
- Before the run the host prints `check.Source`'s needs, each marked granted or not by
  `check.Outside`. It runs anyway, so the demo shows the runtime denying them. `arv run --manifest`
  is the refusing variant.
- Budget: `steps=200000`, `timeout=10s`, `alloc_mb=16`. `TestCodemodeBudget` feeds code that would
  make 2^40 calls; the steps budget stops it. (Unbounded recursion hits the call-depth limit first,
  10000.)
- Denials are read back from the log (`res.error[1] == "capability"`) and printed by call
  (`read_file(".env")`, the url of an `http` hash), never by message: a denial's message names
  the grants the run held, as absolute paths.
- `-record run.jsonl` writes the code to `run.arv`. `-replay` reads both; the header's
  `script_sha256` ties them.

**D4, runbook**

- Three host effects. `k8s_plan` and `k8s_apply` need `k8s(ns)`; `approve(role, summary)` needs
  `approver(role)`, a host kind with exact match.
- Why a kind of its own: asking a person is an effect, and which role is asked is the host's choice.
  A script granted `approver("ops")` cannot ask `security`; the call is denied before anyone is
  asked (`TestRunbookApproverIsAGrant`). The header's grants list the roles a run could ask.
- `approve` returns a plain Boolean. Only `y` or `yes` approves. Answers come from `-answers FILE`
  (one per line, then no) or the terminal; one goroutine reads the terminal per process, and a
  wait honours `t.Ctx`. A closed terminal is a no.
- The fake cluster can live in a JSON file (`-cluster`), so a crashed run and its resume share it.
- `-audit FILE` prints each `host:approve` and `host:k8s_apply` record with its time: the header's
  `started` plus the record's `at`.
- Crash test: the test binary re-runs itself as the host (`RUNBOOK_TEST_CHILD`, a `beforeApply`
  hook that hangs for prod), records with `-fsync`, and the parent SIGKILLs it once the prod
  approval is logged. The resume gets answers that all say no: a second asking would stop prod.
  It asks nobody, leaves staging at one apply, and applies prod once. Mutation: running the resume
  live (`opts.Resume` unset) fails the test.

**Shipped logs**

- `record.sh` records in `/tmp/arv-codemode` and `/tmp/arv-runbook`, so the logs hold those
  directories (header `cwd`, codemode's canonical `fs_read` grant `/private/tmp/...`) and no path
  of the recording machine's user.
- `TestCodemodeShippedLogs` and `TestRunbookShippedLogReplays` skip while the header `cwd` is
  absolute (lane L4). Both replays pass today by hand; neither depends on the cwd.

## Verification

```bash
go test -count=1 -timeout 10m ./examples/codemode ./examples/runbook
go test -count=1 -timeout 10m -tags arv_treewalk ./examples/codemode ./examples/runbook
go vet ./examples/codemode ./examples/runbook
```

## Limits

- Not Phase 14 code mode: no "run Arv" tool inside a conversation, no MCP, no typed tools.
- The code-writing model call is outside Arv: not logged, not under `usd_cents`.
- The runbook's log names the role asked, not the person. The host does not enforce that an apply
  follows a yes; the script does.

## Docs to add

For the README, after the "Host effects (embedding)" paragraph:

> `examples/codemode` is code mode (demo D2): a model writes an Arv program about the files in a
> data directory, the host runs `arv check` on it, prints which needs fall outside its grant, and
> runs it with `fs_read` of that directory alone, a budget and a recording. In the prompt-injected
> scenario the code also tries to read `.env`, write a copy and post it out; each is denied, and
> the answer still comes out. `examples/runbook` (demo D4) adds `approve(role, summary)`, a host
> effect under its own kind, `approver(role)`: it asks a person before each `k8s_apply`, is logged
> like any effect, so `-audit` prints who was asked to approve what and when, and a resume after a
> crash does not ask again.

For `docs/language.md`, nothing: no syntax or builtin changed.
