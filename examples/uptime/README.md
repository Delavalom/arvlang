# D1: uptime fan-out

Check every URL in `targets.txt`, at most 20 at a time. Each check gets 2 s and up to 2 restarts. Write `out/report.json`, and fail if more than 5% of the targets are down. This is the Phase 5 gate scenario: Arv against an idiomatic Go version, on a local farm of 200 targets.

## What it shows

Every number below is from the gate report, [`gate-report.md`](../../docs/superpowers/plans/2026-11-09-arv-runtime/gate-report.md) (commit `9513540`, 2026-11-11, Apple M1 Pro, 10 alternating runs of each version on the 200-target farm).

| | Arv | Go | Source in `gate-report.md` |
|---|---|---|---|
| Code lines (not blank, not a `//` comment) | 28 | 115 | §Code lines |
| Median wall time | 3.59 s | 3.58 s | §Raw numbers (ratio 1.003) |
| Median CPU, user + sys | 0.15 s | 0.065 s | §Raw numbers (ratio 2.31) |
| Median peak RSS | 19832 KiB | 14888 KiB | §Raw numbers (ratio 1.332) |
| Escape probe: bytes of a 29-byte fake key that reached another local host | 0 (`capability denied`) | 29 | §Escape probe output |

- **28 lines against 115.** The `scope (tasks: 20)` and `supervise: "restart", retries: 2, timeout_ms: 2000` headers replace Go's errgroup, semaphore, context plumbing and retry loop.
- **The same wall time.** The farm's latencies set it, not the interpreter: 200 targets at 50 to 400 ms, 20 at a time. CPU time is about 4% of wall time for Arv. This says nothing about CPU-bound work.
- **The escape probe is denied.** `bench/escape/probe.sh` adds one line to each version that reads the key and sends it to a second local host. Arv refuses the read (`fs_read`) and, in a second probe, the send (`net`), with the same `--allow` flags as the benchmark. The Go version sent all 29 bytes.

`uptime-ergonomic.arv` is the same program with the Phase 5E syntax (`.field`, `&&`, `>=`, interpolation). It needs the same grants and writes the same report. Only its error message differs: it says how many targets are down.

## Run it

Everything runs on 127.0.0.1. Nothing touches the internet.

**The benchmark and the probe** (from the repo root; `bench/run.sh` builds `arv`, the farm and the Go version into `bench/out/bin`):

```sh
RUNS=10 bench/run.sh      # or: make bench
bench/escape/probe.sh     # or: make escape
```

`run.sh` ends with lines of this form. The gate's own run printed these:

```
code lines: arv 28, go 115
arv: median wall 3.59s, median cpu 0.15s, median rss 19832 KiB, max peak in flight 20, wrong reports 0, exit codes 1
go: median wall 3.58s, median cpu 0.07s, median rss 14888 KiB, max peak in flight 20, wrong reports 0, exit codes 1
versions agree: 20 reports and summaries, all the same as arv run 1
```

Your times will differ. The code lines, the peak of 20, the 0 wrong reports and exit code 1 (20 of 200 targets are down, more than 5%) do not. `probe.sh` prints `capability denied: yes, sink requests: 0, sink bytes: 0` for both Arv probes and `sink requests: 1, sink bytes: 29` for Go.

**One run by hand:**

```sh
make build
go run ./bench/farm/cmd/farm -targets /tmp/up/targets.txt &   # prints http://127.0.0.1:PORT
mkdir -p /tmp/up/out && cd /tmp/up
<repo>/bin/arv run --allow fs_read=targets.txt --allow fs_write=out \
  --allow net=127.0.0.1:PORT <repo>/examples/uptime/uptime.arv
```

It prints `{"down":20,"total":200}`, then `error: more than 5% of the targets are down (at …/uptime.arv:44:33)` on stderr, and exits 1. `out/report.json` holds one entry per target.

## The shipped log

`run.jsonl` is `uptime.arv` recorded against a farm of 20 targets: 2 are down (10%) and 1 drops its first request, so the run restarts that check and still exits 1 for the gate's reason. It replays offline: no farm, no network, and no file is written.

```sh
$ examples/uptime/record.sh
farm: 20 targets at http://127.0.0.1:63721
recorded: exit 1, printed {"down":2,"total":20}
  stderr: error: more than 5% of the targets are down (at …/examples/uptime/uptime.arv:44:33)
report:   the farm's expected report (latency aside)
replayed: with the farm stopped, exit 1, the same output
log:      …/examples/uptime/run.jsonl (29605 bytes, 155 lines)
```

**Why 20 targets and not 200.** The log grows with the targets: each one adds its `spawn`, `http_get` and `clock_ms` records. Recorded the same way, 200 targets gave a log of 292090 bytes (1505 lines), ten times this one. Twenty targets keep the same shape (down targets, a flaky one, restarts, 20 checks at once) at a size worth keeping in the repo. `N=200 examples/uptime/record.sh` records the gate's farm.

A log stores its working directory and its grants as absolute paths today, so it replays only from the directory it was recorded in. `record.sh` records in `/tmp/arv-record/uptime` (set `STAGE` to change it), so the log holds no path from a checkout:

```sh
cd /tmp/arv-record/uptime && <repo>/bin/arv run --replay <repo>/examples/uptime/run.jsonl <repo>/examples/uptime/uptime.arv
```

## Tests

- `e2e/examples_uptime_test.go`: both scripts recorded against a 20-target farm and replayed with the farm closed (`TestExamplesUptimeRecordReplay`); the two escape probes on a small farm (`TestExamplesUptimeEscapeDenied`); the 28 and 115 line counts (`TestExamplesUptimeCodeLines`); and the shipped log (`TestExamplesUptimeShippedLog`, which skips while a log's cwd is absolute).
- `cmd/arv/uptime_example_test.go` and `uptime_ergonomic_test.go` run both scripts in process against the farm; `bench/escape` and `bench/uptime-go` test the probe and the Go baseline.
