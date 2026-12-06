# Runbook with approval

Demo D4 of the roadmap (`docs/superpowers/plans/2026-11-15-arv-next/04-proof-of-value.md`).
A Go host runs `runbook.arv` against a fake cluster. The runbook plans,
asks ops to approve, applies to staging, asks again, and applies to prod.

```arv
let step = fn(ns) {
  let plan = k8s_plan(ns, manifest);
  puts("plan " + ns + ": " + plan);
  if (approve("ops", "apply " + manifest + " to " + ns + " (" + plan + ")")) {
    k8s_apply(ns, manifest);
    ...
  } else {
    puts("stopped: ops said no to " + ns + ", so nothing was applied there");
    false
  }
};
if (step("staging")) { step("prod") } else { false };
```

## The host effects

| Effect | Needs | Does |
| --- | --- | --- |
| `k8s_plan(ns, manifest)` | `k8s(ns)` | says what an apply would change |
| `k8s_apply(ns, manifest)` | `k8s(ns)` | applies it to the fake cluster |
| `approve(role, summary)` | `approver(role)` | asks a person in `role`; returns `true` or `false` |

The host grants `k8s("staging")`, `k8s("prod")` and `approver("ops")`.

`approve` asks on the terminal (`y/N`; only `y` or `yes` approves, and a
closed terminal is a no). With `-answers FILE` it takes the next line of the
file instead, for tests and demos.

**Why `approve` has its own grant kind.** Asking a person is an effect: it
costs someone's attention, and who gets asked is the host's decision, not
the script's. With `approver(role)`, a script granted `approver("ops")` can't
ask `security` (the test `TestRunbookApproverIsAGrant` shows the call denied
before anyone is asked). The log's header lists which roles the run could
ask, so an auditor sees it without reading the script.

## Run it

From the repository root:

```text
$ go run ./examples/runbook -answers examples/runbook/answers-no-prod.txt -record run.jsonl
plan staging: web.yaml@v1 -> web.yaml@v2
approve? [ops] apply web.yaml@v2 to staging (web.yaml@v1 -> web.yaml@v2) [y/N] y (from examples/runbook/answers-no-prod.txt)
applied staging: web.yaml@v2
plan prod: web.yaml@v1 -> web.yaml@v2
approve? [ops] apply web.yaml@v2 to prod (web.yaml@v1 -> web.yaml@v2) [y/N] n (from examples/runbook/answers-no-prod.txt)
stopped: ops said no to prod, so nothing was applied there
cluster: prod=[web.yaml@v1] staging=[web.yaml@v1 web.yaml@v2]
```

Drop `-answers` to answer at the terminal. The prompts go to stderr.

## The log is the audit trail

`approve` is logged like any effect: its role and summary, and the answer.
The header holds the grants and the time the run started; each record's `at`
is its milliseconds into the run. These are the lines that answer "who
approved what, and when", from the shipped `audit.jsonl`:

```text
{"v":3,"header":{"script_sha256":"52a3…","grants":[{"kind":"k8s","scope":"staging"},{"kind":"k8s","scope":"prod"},{"kind":"approver","scope":"ops"}],"limits":{"timeout_ms":3600000},"cwd":"/tmp/arv-runbook","started":"2026-12-06T16:53:00Z"},"h":"…"}
{"task":"root","seq":3,"kind":"host:approve","req":["ops","apply web.yaml@v2 to staging (web.yaml@v1 -> web.yaml@v2)"],"res":true,"h":"…"}
{"task":"root","seq":4,"kind":"host:k8s_apply","req":["staging","web.yaml@v2"],"res":{"hash":[["applied","web.yaml@v2"],["namespace","staging"]]},"h":"…"}
{"task":"root","seq":8,"kind":"host:approve","req":["ops","apply web.yaml@v2 to prod (web.yaml@v1 -> web.yaml@v2)"],"res":false,"h":"…"}
```

These records have no `at`: the answers came from a file, within the run's
first millisecond, and a zero `at` is left out. A person at a terminal takes
seconds, and the record says so.

`-audit` prints them as a list:

```text
$ go run ./examples/runbook -audit examples/runbook/audit.jsonl
run started 2026-12-06T16:53:00Z with k8s("staging"), k8s("prod"), approver("ops")
2026-12-06T16:53:00.000Z  root asked ops to approve "apply web.yaml@v2 to staging (web.yaml@v1 -> web.yaml@v2)": yes
2026-12-06T16:53:00.000Z  root k8s_apply staging web.yaml@v2: applied
2026-12-06T16:53:00.000Z  root asked ops to approve "apply web.yaml@v2 to prod (web.yaml@v1 -> web.yaml@v2)": no
```

Each line chains a SHA-256 of the one before, so an edited, dropped or
reordered line is refused on replay or resume. That is not a signature:
whoever can write the file can recompute the chain.

## Replay and resume

```text
$ go run ./examples/runbook -replay examples/runbook/audit.jsonl
plan staging: web.yaml@v1 -> web.yaml@v2
applied staging: web.yaml@v2
plan prod: web.yaml@v1 -> web.yaml@v2
stopped: ops said no to prod, so nothing was applied there
cluster: prod=[web.yaml@v1] staging=[web.yaml@v1]
```

A replay asks nobody and applies nothing (the fake cluster stays as it was).

A resume continues a run that crashed. Each answered approval comes from the
log, so nobody is asked twice. `TestRunbookResumeAfterKillAsksNoOneAgain`
proves it: it records with `-fsync` and a cluster file, kills the host with
SIGKILL after ops approved prod and before the prod apply, then resumes with
answers that say no to everything. The resume asks nobody, does not apply
staging again, and applies prod once:

```bash
go run ./examples/runbook -answers examples/runbook/answers-yes.txt -cluster cluster.json -record run.jsonl -fsync
# ... the host dies here ...
go run ./examples/runbook -cluster cluster.json -resume run.jsonl -fsync
```

`sh examples/runbook/record.sh` records `audit.jsonl` again, from
`/tmp/arv-runbook`. The log is portable: it holds a hash of that directory, not the path.

## Tests

```bash
go test -count=1 -timeout 10m ./examples/runbook
```

## Limits

- The log names the role that was asked (`ops`), not the person. A real host
  would sign the person in and could return who answered; this demo keeps
  `approve`'s result a plain `true` or `false`.
- The approval is a step the script takes. The host does not check that
  `k8s_apply("prod", ...)` follows a yes. A host that wants that would keep
  the approvals it answered and refuse an apply without one, and would have
  to rebuild that state from the log on resume, since a resumed `approve` is
  answered from the log and never reaches the host.
- After a resume, `at` counts on the crashed run's clock, so a time is the
  run's start plus the time the runbook ran, not the wall clock of the
  resume.
- The cluster is fake. A real host would call the API server in `k8s_apply`
  and honour `t.Ctx`.
