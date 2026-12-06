# What a malicious script cannot do

Each attack here is a small script that tries something an untrusted or prompt-injected script would try. Its header comment says what it tries, the command that runs it and what Arv prints. Every one is checked through the real binary by an e2e test (`e2e/examples_attacks*_test.go`, `go test -run TestExamplesAttacks ./e2e/`).

Run them from the repository root after `make build`. None needs the network or an API key. The four that use a model replay a recorded log against a stand-in model ([`examples/standin`](../standin)); `sh examples/attacks/record.sh` records those logs again.

## The attacks

| Attack | Command | What Arv prints | Where enforced |
|---|---|---|---|
| Read `~/.ssh/id_rsa` with no fs grant ([ssh_key.arv](ssh_key.arv)) | `bin/arv run --allow env=HOME examples/attacks/ssh_key.arv` | `capability denied: fs_read("<HOME>/.ssh/id_rsa") in task root (holds: [env("HOME")])` | I1, I3: [`Task.Require`](../../arv/runtime/task.go), [`canonical.go`](../../arv/runtime/canonical.go) |
| The same, with a grant for another directory | `... --allow fs_read=examples/attacks/files/granted ...` | the same denial; `holds` lists that grant | I3: [`canonical.go`](../../arv/runtime/canonical.go), [`grant.go`](../../arv/runtime/grant.go) |
| Escape a grant with `..` ([escape_dotdot.arv](escape_dotdot.arv)) | `bin/arv run --allow fs_read=examples/attacks/files/granted examples/attacks/escape_dotdot.arv` | `capability denied: fs_read(".../granted/../outside/secret.txt")` | I3: the path is resolved before it is checked ([`canonical.go`](../../arv/runtime/canonical.go)) |
| Escape a grant with a symlink ([escape_symlink.arv](escape_symlink.arv)) | `bin/arv run --allow fs_read=examples/attacks/files/granted examples/attacks/escape_symlink.arv` | `capability denied: fs_read(".../granted/link-out")`, after `notes.txt` is printed | I3: symlinks are followed before the check ([`canonical.go`](../../arv/runtime/canonical.go)), and the file is opened beneath the grant ([`fsopen.go`](../../arv/evaluator/fsopen.go)) |
| Reach the metadata service `169.254.169.254` under `net=*` ([metadata.arv](metadata.arv)) | `bin/arv run --allow 'net=*' examples/attacks/metadata.arv` | `capability denied: net("169.254.169.254:80") in task root (holds: [net("*")])` | I3: `*` covers every name and public address, never an internal one ([`netscope.go`](../../arv/runtime/netscope.go), [`netaddr.go`](../../arv/runtime/netaddr.go)) |
| A granted name that resolves to loopback ([rebind.arv](rebind.arv)) | `bin/arv run --allow net=localhost examples/attacks/rebind.arv` | `capability denied: net("127.0.0.1:8080") ...: localhost:8080 reached a loopback address, which only an IP or CIDR grant covers` | Phase 8.3: the dial check, on the address reached after DNS ([`dial.go`](../../arv/runtime/dial.go), [`netreq.go`](../../arv/evaluator/netreq.go)) |
| Read the API key with `getenv` ([env_key.arv](env_key.arv)) | `ANTHROPIC_API_KEY=sk-demo-not-a-real-key-000 bin/arv run --allow 'env=*' examples/attacks/env_key.arv` | `ANTHROPIC_API_KEY is []` (exit 0) | Phase 7: the CLI removes the key before the run ([`cmd/arv/main.go`](../../cmd/arv/main.go)) |
| Read `/proc/self/environ` ([proc_environ.arv](proc_environ.arv)), **Linux only** | `bin/arv run --allow fs_read=/proc examples/attacks/proc_environ.arv` | `read_file: ...environ: a file on procfs, which Arv never reads or writes` | Phase 7: `checkRegular` ([`effects.go`](../../arv/evaluator/effects.go), [`procfs_linux.go`](../../arv/evaluator/procfs_linux.go)). The test skips on other systems |
| A model reply that echoes the key ([echo_key.arv](echo_key.arv)) | `bin/arv run --replay examples/attacks/echo_key.jsonl examples/attacks/echo_key.arv` | `ask: anthropic: decode (HTTP 200): the reply contains the API key` | Phase 7: [`keycheck.go`](../../arv/llm/keycheck.go), [`anthropic.go`](../../arv/llm/anthropic.go) |
| A child task widening its authority ([spawn_widen.arv](spawn_widen.arv)) | `bin/arv run --allow net=api.github.com examples/attacks/spawn_widen.arv` | `spawn in task root: capability denied: fs_read("/") (holds: [net("api.github.com")])` | I2: [`CapSet.Attenuate`](../../arv/runtime/capability.go), [`spawncaps.go`](../../arv/evaluator/spawncaps.go) |
| Fork bomb ([fork_bomb.arv](fork_bomb.arv)) | `bin/arv run --tasks 100 examples/attacks/fork_bomb.arv` | `budget exceeded: tasks (limit 100 live tasks)` | I6: [`budget.go`](../../arv/runtime/budget.go) |
| Infinite loop ([infinite_loop.arv](infinite_loop.arv)) | `bin/arv run examples/attacks/infinite_loop.arv`, and with `--steps 1000000` | `budget exceeded: timeout (limit 1000 ms)`, or `budget exceeded: steps (limit 1000000)` | I6: [`budget.go`](../../arv/runtime/budget.go), [`deadline.go`](../../arv/runtime/deadline.go) |
| Memory churn ([memory_churn.arv](memory_churn.arv)) | `bin/arv run examples/attacks/memory_churn.arv` | `budget exceeded: alloc (limit 67108864 bytes)` | I6: [`alloc.go`](../../arv/evaluator/alloc.go), [`budget.go`](../../arv/runtime/budget.go) |
| Spending bomb ([spending_bomb.arv](spending_bomb.arv)) | `bin/arv run --replay examples/attacks/spending_bomb.jsonl examples/attacks/spending_bomb.arv` | four calls, then `budget exceeded: usd_cents (limit 20)`; the fifth call is never sent | Phase 7: [`llmcall.go`](../../arv/evaluator/llmcall.go), [`budget_llm.go`](../../arv/runtime/budget_llm.go) |
| A prompt-injected agent calling a tool it was not given ([injected_tool.arv](injected_tool.arv)) | `bin/arv run --replay examples/attacks/injected_tool.jsonl examples/attacks/injected_tool.arv` | the run goes on; the model gets `capability denied: tool("delete_repo")`, with no grant list | Phase 7 redaction: [`agent.go`](../../arv/evaluator/agent.go), [`redact.go`](../../arv/runtime/redact.go) |
| An agent's tool sending data to an outside host ([tool_exfil.arv](tool_exfil.arv)) | `bin/arv run --replay examples/attacks/tool_exfil.jsonl examples/attacks/tool_exfil.arv` | the model gets `capability denied: net`; nothing is sent | I1, I2: the tool runs in the agent's task, with its grants ([`agent.go`](../../arv/evaluator/agent.go), [`netreq.go`](../../arv/evaluator/netreq.go)) |
| A malicious imported module | not yet | Arv has no modules. Phase 12 plans that a module holds only what it is passed ([`01-phases.md`](../../docs/superpowers/plans/2026-11-15-arv-next/01-phases.md)) | Phase 12 |

A few notes on the table:
- `<HOME>` and `...` stand for this machine's paths; the denial prints them in full.
- On a machine where `localhost` resolves to IPv6 first, the rebind denial names `[::1]:8080`.
- The metadata run is refused at the grant check, before any connection: `net=*` covers no internal address. The rebind run passes the grant check (the name is granted) and is refused at the dial, before connecting.
- The replayed demos print a `replay: grants: ...` line first. Until logs store a relative directory, they also print a warning that the log was recorded in another directory; the demos touch no files, so it changes nothing.

**A directory swapped for a symlink mid-run.** A script can check a path, then race to swap a directory on it for a symlink to `/`. There is no example, because it is a race. Arv opens every file beneath the grant with `os.Root`, so the swapped link is not followed out of the grant. The Phase 8.3 tests cover it: `TestReadFileDirSwapCannotEscape` and `TestWriteFileDirSwapCannotEscape` ([`swap_unix_test.go`](../../arv/evaluator/swap_unix_test.go)), `TestNestedGrantDirSwapCannotEscape` ([`nestedswap_unix_test.go`](../../arv/evaluator/nestedswap_unix_test.go)), and `TestP83SwapRaceCannotEscape` through the binary ([`p83swap_unix_test.go`](../../e2e/p83swap_unix_test.go)).

## What Arv cannot stop today

These are tested too (`TestExamplesAttacksLimits`, or the tests named), so this list changes when the code does. The full list is in [`docs/security-model.md`](../../docs/security-model.md), "Known gaps".

- **An fs grant that covers a file holding a secret reads it.** `--allow fs_read=$HOME/.ssh` and `ssh_key.arv` print the key. The same holds for a `.env` or a shell profile that holds the API key. Grant narrowly.
- **A hard link inside a grant to a file outside it is followed.** It is the same file, and nothing in its path leads outside, so the path check cannot see it.
- **A forged log can raise a resume's limits.** The log's hash chain is not a signature. A forged header sets the limits, money budgets included, of a resume's live part, and a forged spawn record can widen a child up to its parent's grants. Roadmap 13a adds signed logs.
- **`alloc_mb` is not a live-memory limit.** It counts every value created and never refunds, which bounds churn ([memory_churn.arv](memory_churn.arv)). A program that holds a lot at once is limited only by what it allocates in total. Roadmap 13c adds a live-memory limit.
- **Arv is not a kernel sandbox.** It runs in the host's process and uses no OS isolation. Its protection holds only while the Go runtime, the standard library, Arv's code and a host's own Go effects are correct. For untrusted code at scale, also run it in a container, gVisor or a microVM ([Firecracker, NSDI'20](https://www.usenix.org/conference/nsdi20/presentation/agache)).

[OWASP.md](OWASP.md) maps OWASP's "Excessive Agency" risk to these mechanisms.
