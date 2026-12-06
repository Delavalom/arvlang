# D3: kill -9 an agent, then resume it

A research agent reads three incident notes, one tool call at a time, and answers which outage was longest. `run.sh` kills it with `kill -9` in the middle of a model call, resumes it from its log, and checks three things:

- The resume sends the model only the call that was in flight, byte for byte, and the call after it. No completed model call is sent again, so none is charged again.
- No tool runs twice. Each note is read once, before or after the kill.
- A replay of the finished log prints the same bytes, offline, with no key and no model.

It needs Go and nothing else: no API key and no network. The model is [`examples/standin`](../standin), a scripted stand-in for the Messages API on 127.0.0.1.

## Files

| File | What it is |
|---|---|
| `research.arv` | The agent. It holds the model, two tools (`list_sources`, `read_source`) and `fs_read` on `sources/`, nothing else. |
| `sources/` | The three notes and their index. |
| `model.json` | The stand-in's rules: list the notes, read them one by one, then answer. Each reply waits 400 ms (`delay_ms`). |
| `run.sh` | The demo below. |
| `run.jsonl` | A log of the demo's killed and resumed run. `record.sh` regenerates it. |

## Run it

```sh
examples/resume/run.sh
```

1. Start the stand-in with `-log` (it lists each request as it arrives, with a hash of its body) and `-hang 4` (it never answers request 4).
2. Record the run: `arv run --record run.jsonl --fsync ...`.
3. When the stand-in has request 4, `kill -9` the run. Model call 4 is in flight.
4. Resume: `arv run --resume run.jsonl ...` with the same grants.
5. Compare the stand-in's requests: request 5 has request 4's hash.
6. Count the log's records: one `llm` record per model call, one `read_file` record per tool read.
7. Replay the log with no key and no `ARV_ANTHROPIC_URL`.

## A real transcript

```
$ examples/resume/run.sh
== 1. Start the stand-in model. It will hold request 4.
== 2. Record the agent run.
== 3. The stand-in got request 4. kill -9 the run.
   it printed:           0 bytes
   its log holds:        3 model calls, 3 tool reads
== 4. Resume from the log.
The longest outage was orders-db on 2026-11-12, down 47 minutes, because its disk filled with write-ahead log after a replica fell behind.
== 5. What the stand-in got.
   request 1 sha256=2d8143af21a9 default
   request 2 sha256=62cd69c2f111 rule=4
   request 3 sha256=2201ccd5b3ec rule=3
   request 4 sha256=41abfad01a94 rule=2 held
   request 5 sha256=41abfad01a94 rule=2
   request 6 sha256=df2d1d1e2c99 rule=1
   request 5 is request 4 sent again, byte for byte (sha256=41abfad01a94).
== 6. The finished log.
   model calls:          5; the stand-in got 6 requests (one sent twice: the call in flight)
   tool reads:           4: index.txt api-gateway.md orders-db.md cdn-edge.md
   read twice:           none
== 7. Replay the finished log offline: no key, no model.
   the replay printed the same bytes as the resume.
   requests sent:        0
```

How to read it:

- Before the kill, the log holds 3 model calls and 3 reads (the index and two notes). Call 4 was in flight, so the log has its budget reservation (`llm_reserve`) and no `llm` record.
- The resume replays those 6 effects from the log. It sends nothing for them and reads no file. Then it sends call 4 again (request 5, the same hash as request 4), reads the third note, and sends call 5 (request 6).
- The model got 6 requests for 5 model calls. The extra one is the call that was in flight. Each `llm` record carries the usage the scope was charged, so 5 records are 5 charges.
- The replay sends nothing and prints the same answer, byte for byte.

The e2e test `TestExamplesResumeKillNine` (`e2e/examples_resume_test.go`) checks more: requests 4 and 5 are byte for byte what an uninterrupted run sends, and a note edited after the kill does not change what the resume sends, so the resume did not read it again.

## The shipped log

`run.jsonl` is the log of one `run.sh` run, regenerated with:

```sh
examples/resume/record.sh
```

A log stores its working directory and its grants as absolute paths today, so it replays only from the directory it was recorded in. `record.sh` records in `/tmp/arv-record` (set `STAGE` to change it), so the log holds no path from a checkout. To replay it:

```sh
examples/resume/record.sh   # or copy research.arv and sources/ to /tmp/arv-record/examples/resume
cd /tmp/arv-record && arv run --replay <repo>/examples/resume/run.jsonl examples/resume/research.arv
```

## What it builds on

The Phase 6x7 tests do the same through the binary with a test server: `e2e/p67_resume_test.go` (a kill in a model call, and in a tool) and the tests listed in `docs/superpowers/plans/2026-11-09-arv-runtime/16ze-p67-e2e.md`. The README's "Record, replay and resume" section has the rules: a resume replays each task while the log has records for it, then runs it live and appends to the log.
