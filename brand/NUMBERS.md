# Numbers on the cards

Every number on a card, where it comes from and how to check it. Counts from the code were taken at `ae2b418` (main, 2026-12-06). If a number changes, update the card and this file together.

| Number | Card text | Source | How to check |
|---|---|---|---|
| **28** lines, **115** in Go | "lines to check 200 test sites" | Phase 5 gate, criterion 1: `examples/uptime/uptime.arv` against the Go baseline `bench/uptime-go`, code lines only, measured at `9513540` on 2026-11-11 | [`gate-report.md`](../docs/superpowers/plans/2026-11-09-arv-runtime/gate-report.md) §Code lines and §Verdict per criterion; [`18-phases-3-8-report.md`](../docs/superpowers/plans/2026-11-09-arv-runtime/18-phases-3-8-report.md) §The gate |
| **200** test sites | "to check 200 test sites" | The gate's farm: 200 local HTTP targets (`-n 200`, 50 to 400 ms, on 127.0.0.1) | `gate-report.md` §Setup; `bench/farm` |
| about **3.6** seconds | "Both finished in about 3.6 seconds" | Gate criterion 2: median wall time 3.59 s (Arv) and 3.58 s (Go), 10 alternating rounds on an M1 Pro. The time is set by the farm's delays, not by the interpreter (see "Reading the numbers honestly") | `gate-report.md` §Raw numbers and §Reading the numbers honestly |
| **0** bytes, all **29** | "bytes of the key got out" / "The Go version sent all 29" | Gate criterion 5, the escape probe: a 29-byte fake key in a temp `HOME`; one added line tries to send it to a second local host. Arv: `capability denied`, 0 bytes reached the sink. Go: 29 of 29 bytes | `gate-report.md` §Escape probe output; rerun with `make escape` |
| **431** bugs planted | "bugs planted on purpose" / "The tests now catch every one that changes what the code does" | Mutation testing, round 1 across ten phases: 431 mutants tried, 407 caught at once. After follow-up rounds every one is caught except one Phase 4 mutant that is equivalent (it does not change behaviour) | [`18-phases-3-8-report.md`](../docs/superpowers/plans/2026-11-09-arv-runtime/18-phases-3-8-report.md) §Mutation testing per phase; [`docs/invariants.md`](../docs/invariants.md) §Mutation rounds |
| **8** rules | "the language enforces on every run" | The invariants I1 to I8 (no ambient authority, attenuation only, check at use, structure, fail fast, budgets only shrink, effects logged, no shared mutable state). They are tested, not yet proven | [`docs/invariants.md`](../docs/invariants.md) |
| **1,168** tests | "1,168 tests" | Go test functions in the repository | `grep -rh '^func Test' --include='*_test.go' . \| wc -l` |
| **43** | "plus 43 that feed it random input" | Go fuzz targets in the repository | `grep -rh '^func Fuzz' --include='*_test.go' . \| wc -l` |
| **521** changes in 2026 | "changes to the code in 2026" | The founder's 2026 git story (git2026, own-repos mode) counts 521 commits to Arv this year. The same count from this repository: commits reachable from main since 2026-01-01, merges included | `git log --since=2026-01-01 --until=2027-01-01 --oneline main \| wc -l` (521 at `ae2b418`) |

Card copy says "changes" for commits and "test sites" for the farm's targets, so a reader outside software follows it.
