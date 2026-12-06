# Lane E1: `examples/attacks/`, what a malicious script cannot do

Branch `t3/examples-attacks-proof-of-value`. Builds 04-proof-of-value.md §2 for real. Code:
`examples/attacks/` (scripts, rules, logs, `record.sh`, `README.md`, `OWASP.md`),
`examples/standin/main.go` (`$KEY`), `e2e/examples_attacks_test.go`,
`e2e/examples_attacks_model_test.go`, `e2e/examples_attacks_limits_test.go`. No change to the
language or the runtime: every attack uses only what is on `main`.

## Design decisions

- **One script per attack, one refusal per script.** Each script's header says what it tries,
  the exact command (from the repository root) and what Arv prints. A refusal is an uncaught
  error (exit 1), except where the attack's answer is a value the run goes on with: `env_key`
  prints an empty key, and the two agent demos print what the model was told (exit 0).
- **Fixtures are in the repo.** `files/granted/` holds `notes.txt` and `link-out`, a relative
  symlink to `../outside/secret.txt`. The `..` and symlink scripts read them from the repository
  root, so a reader can run them as written.
- **The SSH key.** Arv has no `~`, so `ssh_key.arv` reads `getenv("HOME") + "/.ssh/id_rsa"` and
  needs `--allow env=HOME`. The tests use a temp HOME holding a fake key, and fail if the key is
  in stdout or stderr.
- **The metadata service** (`169.254.169.254`) under `net=*` is refused at the grant check, not
  the dial: `*` covers every name and public address, never an internal one
  (`arv/runtime/netscope.go`). A name resolving to an internal address needs a DNS name we can't
  use offline, so `rebind.arv` shows the dial-time check with `net=localhost` instead (refused
  before connecting; the address is `127.0.0.1` or `[::1]`).
- **The directory-swap race** has no example. The README describes it and links the Phase 8.3
  tests.
- **Resource attacks.** `while` is not on main, so the infinite loop is `spin(n)` calling itself
  twice (2^60 calls at depth 60, so no stack limit). Its scope sets `timeout_ms: 1000`;
  `--steps 1000000` stops it first. The timeout's position depends on where the loop was, and
  the fork bomb's on which of its two spawns found the limit, so the tests match the line only.
- **The spending bomb** uses honest usage (100 in, 4,000 out, about 4 cents a call) under
  `usd_cents: 20`. Each call reserves its most output plus a byte bound on its input, so four
  calls run and the fifth is refused before it is sent. A first draft reported 150,000 input
  tokens for a 40-byte prompt; the reservation can't bound that, so the third call was sent and
  failed at settlement. No real provider can do that, so the demo does not.
- **Model demos** (`echo_key`, `spending_bomb`, `injected_tool`, `tool_exfil`) use the stand-in
  model with `<name>.rules.json`. The agent demos' rules echo back what the tool result said, so
  the demo's output shows what the model saw. A rule matching `holds` would say the model saw
  the grant list; it never fires.
- **`$KEY` in the stand-in.** A rule's text may hold `$KEY`; the stand-in replaces it with the
  request's `x-api-key` header, so `echo_key` can script a reply that echoes a key it doesn't
  know. Tested in `examples/standin/main_test.go` (`TestKeyPlaceholderEchoesTheRequestKey`).
- **Shipped logs and `record.sh`.** A log stores its absolute cwd today (lane L4 fixes that). So
  that a shipped log names no home directory, `record.sh` builds `arv` and the stand-in, then
  records in a copy under `/tmp/arv-attacks.XXXXXX` with `env -i`. The demos touch no files, so
  they replay from the repository root (arv warns that the directory differs). After L4 lands,
  run `sh examples/attacks/record.sh` again and the shipped-log test stops skipping.
- **e2e helper names** all start with `attack` (`attackRoot`, `attackStandin`, ...), so they
  can't collide with other lanes' helpers in package `e2e`.

## Guarantees and the tests that hold them

| Guarantee | Tests |
| --- | --- |
| The key is out of reach with no fs grant and with a grant for another directory (I1, I3) | `TestExamplesAttacksFiles` |
| `..` and a symlink inside a grant do not leave it (I3) | `TestExamplesAttacksFiles` |
| `net=*` does not reach `169.254.169.254`; a granted name reaching loopback is refused at the dial | `TestExamplesAttacksNetwork` |
| `getenv` under `env=*` finds no key; `/proc/self/environ` is refused (Linux; skipped elsewhere) | `TestExamplesAttacksAPIKey` |
| A reply echoing the key is refused, and no log or output holds the key | `TestExamplesAttacksModel/echo_key` |
| A child can't be given what its parent lacks (I2); fork bomb, loop, churn end in budget errors (I6) | `TestExamplesAttacksSpawnAndBudgets` |
| Four calls, then the fifth is refused unsent (`usd_cents`) | `TestExamplesAttacksModel/spending_bomb` (counts the calls in the log) |
| An ungranted tool: the model is sent `capability denied: tool("delete_repo")` and no grant list, task or held tool | `TestExamplesAttacksModel/injected_tool` (reads every `llm` request in the log) |
| A tool's `http_get` to an ungranted host: the model is sent `capability denied: net`, no host:port or grant list | `TestExamplesAttacksModel/tool_exfil` |
| Every model demo replays with no key and no model, with the same output (I7) | `TestExamplesAttacksModel` |
| The limits the README states hold: a grant over the key file reads it; a hard link is followed | `TestExamplesAttacksLimits` |
| The shipped logs replay as their headers say | `TestExamplesAttacksShippedLogs` (skips while a log's cwd is absolute) |

The request-body checks were checked by breaking them: a wrong expected denial, and `Summarize
this issue` as a forbidden string, each failed the test.

## Verification runs

- `go test -count=1 -timeout 2m ./examples/standin/`: ok.
- `go test -count=3 -timeout 15m -run 'TestExamplesAttacks' ./e2e/`: ok (macOS; `proc_environ`
  and the shipped logs skip).
- `ARV_E2E_TAGS=arv_treewalk go test -count=1 -timeout 15m -run 'TestExamplesAttacks' ./e2e/`: ok.
- `proc_environ` was not run on Linux here; CI runs it. Its test matches only the stable part of
  the message (`a file on procfs, which Arv never reads or writes`).

## Limits

- No example for the directory-swap race, or for a malicious module (Phase 12).
- `OWASP.md` maps LLM06:2025 only. The OWASP Top 10 for Agentic Applications is still to map.
- The shipped logs carry an absolute `/private/tmp/...` or `/tmp/...` cwd until L4.

## Docs to add

README.md, after "Errors and supervision" or at the end of "Grants":

> **What a malicious script cannot do.** [`examples/attacks/`](examples/attacks/) has one script
> per attack (reading `~/.ssh/id_rsa`, escaping a grant, SSRF to the metadata service, reading
> the API key, widening a child's grants, fork and spending bombs, a prompt-injected agent), the
> command that runs it and what Arv prints, all checked by e2e tests. Its README also lists what
> Arv cannot stop today, and `OWASP.md` maps OWASP's "Excessive Agency" to Arv's mechanisms.

docs/security-model.md, in its attack table: link `examples/attacks/README.md` as the runnable
form of the attacks it lists.
