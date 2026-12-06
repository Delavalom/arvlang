# Demos D1 and D3: `examples/uptime` and `examples/resume`

Lane E2 of the examples wave. Two demos from `04-proof-of-value.md` §1, each a folder with a README, a shipped log, a `record.sh` and e2e tests. They use only features on `main`. Code: `examples/uptime/`, `examples/resume/`, `examples/standin/main.go` (two flags), `e2e/examples_uptime_test.go`, `e2e/examples_resume_test.go`, `e2e/examples_resume_script_test.go`.

## Design decisions

**D1, `examples/uptime/`**

- `uptime.arv` and `uptime-ergonomic.arv` moved into the folder (`git mv`). Every reference moved with them: `bench/run.sh`, `bench/startup.sh`, `bench/escape/probe.sh` and its test, `bench/uptime-go/main_test.go`, `bench/README.md`, the `cmd/arv` and e2e tests, `brand/NUMBERS.md`, `docs/language.md`, `03-benchmarks.md` and `04-proof-of-value.md`. The plan files under `2026-11-09-arv-runtime/` and `gate-report.md` still say `examples/uptime.arv`: they record what was measured then, so they stay as written.
- The fuzz seeds (`arv`, `arv/lexer`, `arv/parser`, `arv/check`) and `arv/check`'s size test read `examples/*.arv`. They now also read `examples/*/*.arv`, so the moved files stay seeds, and so do other lanes' demo folders.
- The target farm is `bench/farm`, unchanged: `record.sh` runs `bench/farm/cmd/farm -n 20`, and the e2e test runs `farm.New` in process.
- **20 targets, not 200.** Recorded the same way, 200 targets gave a 292090-byte log (1505 lines); 20 give 29605 bytes (155 lines). Each target adds its `spawn`, `http_get` and `clock_ms` records. With the farm's defaults, 20 targets still have 2 down (10%) and 1 flaky, so the run restarts a check and exits 1 for the gate's reason. `N=200` records the gate's farm.
- Every number in the README comes from `gate-report.md`, with its section named. `TestExamplesUptimeCodeLines` checks the 28 and 115 against the files, counted as `bench/run.sh` counts.

**D3, `examples/resume/`**

- `research.arv` is an agent with two tools, `list_sources` and `read_source`, which read `examples/resume/sources/` under an `fs_read` grant on that folder. It runs under `tokens: 50000, usd_cents: 25, max_turns: 8`.
- `model.json` drives five model calls: list, read three notes one by one, answer. Each rule matches text that only the latest tool result holds (`Service: orders-db`, ...), latest turn first. Each reply waits 400 ms (`delay_ms`).
- **The kill lands on a request, not on a timer.** The stand-in got two flags:
  - `-log FILE`: one line per request as it arrives: `request N sha256=<12 hex> rule=K`. Equal hashes mean equal bytes.
  - `-hang N`: request N is never answered. A held request takes no `tool_use` id, so the requests after a resume are byte for byte what an uninterrupted run sends.
  `run.sh` and the test wait for line 4 of the log, then send SIGKILL. Call 4 is in flight at that moment every time, whatever the machine's load.
- `run.sh` counts from two places: the stand-in's request log (6 requests, request 5 = request 4) and the arv log's effect records (5 `llm`, 4 `read_file`, no path read twice). Its `count` matches only effect lines, because the header's grants carry `"kind"` too.
- **Shipped logs and portability.** A log stores its cwd and absolute grants today. Both `record.sh` scripts record in a staging folder, `/tmp/arv-record` (`STAGE`), laid out like the repo, so the logs hold no path from a checkout. On macOS the grants read `/private/tmp/...`, the cwd `/tmp/...`. The shipped-log tests skip while the header's cwd is absolute; they also check that the log holds no `/Users/`, `/home/` or key.

## Guarantees and the tests that hold them

| Test | Checks |
|---|---|
| `TestExamplesUptimeRecordReplay` | Both scripts, recorded with the README's grants against a 20-target farm: exit 1, `{"down":2,"total":20}`, the farm's expected report, a peak of at most 20. With the farm closed, the replay prints the same, sends nothing and writes no report. |
| `TestExamplesUptimeEscapeDenied` | The two probes of `bench/escape`, one line in the root task: the send is `capability denied: net(...)`, the read of a key outside the grants is `capability denied: fs_read(...)`, and the other host gets no request. |
| `TestExamplesUptimeCodeLines` | 28 and 115 code lines. |
| `TestExamplesResumeKillNine` | Killed with call 4 in flight: the log has 3 `llm`, 4 `llm_reserve`, 3 `read_file` records and no end. A note is edited after the kill. The resume prints the uninterrupted answer; the stand-in gets 6 requests in all, request 5 equals request 4, and requests 1 to 3, 5 and 6 equal the uninterrupted run's requests 1 to 5. The finished log has 5 `llm`, 5 `llm_reserve`, 4 `read_file` records, no file read twice, and no key. Two offline replays print the same answer and send nothing. |
| `TestExamplesResumeRunScript` | `run.sh` prints the README's transcript, with body hashes masked (they change when the request encoding does; the test above checks what they show). Skipped under `-short`: it builds arv and the stand-in. |
| `TestExamplesResumeShippedLog`, `TestExamplesUptimeShippedLog` | The shipped log holds no machine path and no key; it replays once its cwd is relative. |
| `TestLogAndHang` (`examples/standin`) | The log lines, the held request, and tool ids that skip it. |
| `TestP81ExamplesCheck` | Now also runs `arv check` on `examples/uptime/*.arv` and `examples/resume/*.arv`. |

## Known limits

- The shipped logs replay only from `/tmp/arv-record` until lane L4 makes paths relative. Then re-run both `record.sh` scripts and drop the skips if the tests need a new working directory.
- `TestP81ExamplesCheck` names its demo folders (`uptime`, `resume`). Other lanes' folders are not checked until they are added there.
- `run.sh` builds arv with plain `go build`, so `TestExamplesResumeRunScript` ignores `ARV_E2E_TAGS`. `TestExamplesResumeKillNine` uses the suite's binary and covers both engines.

## Verification runs (darwin/arm64, Go 1.26.2, a shared machine)

- `go test -race -count=1 -timeout 3m ./examples/standin/`: ok.
- `go test -count=1 -timeout 15m -run 'TestExamplesUptime|TestExamplesResume|TestP81ExamplesCheck|TestPEUptimeErgonomic' ./e2e/`: ok, and the same with `ARV_E2E_TAGS=arv_treewalk` (run.sh's test aside).
- `go test -count=1 -run Uptime ./cmd/arv/`; `go test ./bench/escape/`; `make bench-test`; the fuzz seeds as tests in `arv`, `arv/check`, `arv/lexer`, `arv/parser`: ok.
- `RUNS=1 bench/run.sh` (`code lines: arv 28, go 115`, `versions agree`) and `bench/escape/probe.sh` (both Arv probes denied, Go 29 bytes) from the new path.

## Docs to add

README, after the "Record, replay and resume" section's last paragraph:

> Two demos show this end to end, with no key and no network. [`examples/resume`](examples/resume) kills a research agent with `kill -9` in the middle of a model call and resumes it: only the call in flight is sent again, no tool runs twice, and a replay prints the same bytes. [`examples/uptime`](examples/uptime) is the Phase 5 gate scenario with its numbers (28 lines against Go's 115, the same wall time, the escape probe denied) and a recorded run that replays offline.

README, in the list of examples or near the first fan-out example:

> `examples/uptime/` checks 200 URLs, 20 at a time, with restarts and a report; its README has the benchmark against Go.
