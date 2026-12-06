# Phase 10, lane L2: tests, fuzzing, mutants, limits and docs

The design is in [`p10-builtins.md`](p10-builtins.md). This file holds the evidence and the text
to paste into `docs/language.md`.

## Guarantees and the tests that hold them

| Guarantee | Tests |
| --- | --- |
| Values and edge cases (empty strings, empty arrays, Unicode, nil values in hashes) | `TestStringBuiltins`, `TestCollectionBuiltins`, `TestMapFilterReduce`, `TestKeysFollowParsedOrder` |
| Argument count and type errors, in the existing style; non-strings (a `secret`) refused by type | `TestStringBuiltinErrors`, `TestCollectionBuiltinErrors`, `TestMapFilterReduceErrors`, `TestStringBuiltinsRefuseNonStrings` |
| Results agree with Go's `strings` package on any bytes | `FuzzStringBuiltins` |
| `slice` never cuts a valid character; it accepts exactly the rune boundaries | `TestSliceInvalidUTF8`, `FuzzStringBuiltins` (oracle: boundaries found by decoding from the start) |
| Charged exactly, before the result is built | `TestStringBuiltinsCharge`, `TestCollectionBuiltinsCharge`, `TestMapFilterCharge`, `TestCaseLengthIsExact`, `FuzzStringBuiltins` |
| I6: `range` is charged first; a huge one fails on `alloc_mb` or the cap, allocating under 1 MiB | `TestRangeIsChargedBeforeItIsBuilt`, `TestRangeCapIsExact`, e2e `TestP10BuiltinsRangeIsBounded` |
| `map` charges before the first callback runs | `TestMapFilterCharge` |
| I6: each element of `map`/`filter`/`reduce` ticks a step | `TestHigherOrderBuiltinsTickSteps` |
| The first error stops the walk; positions stay inside the callback | `TestMapStopsAtTheFirstError`, `TestMapFilterReduceErrors` |
| `sort` is stable and orders strings by bytes | `TestSortIsStableAndByBytes`, `TestSortIsStableOnLongArrays` |
| I7: classified pure, or gated inside (`map`, `filter`, `reduce`) | `TestEveryBuiltinIsPureOrAnEffect`, `TestEveryBuiltinIsClassified` |
| A callback's effects need the task's grants | `TestMapCallbackEffectsNeedGrants` |
| Both engines agree (values, errors, positions, steps, bytes) | `TestP10BuiltinsEnginesAgree`, `FuzzEnginesAgreeSource` (new seeds), `FuzzEnginesAgreeStatements` (generator writes calls to every new builtin) |
| Through the binary: a CSV from JSON, `arv check` asks only for the file grants | e2e `TestP10BuiltinsCSV` |
| I7: the run replays with the input gone and no grant | e2e `TestP10BuiltinsRecordReplay` |

The statement generator (`arv/engine_stmt_test.go`, `sBuiltins`) reaches a new builtin in 79 of the
150 programs of `TestEnginesAgreeOnStatementsProperty`; 39 of those end without an error.

## Fuzzing (foreground, darwin/arm64, a loaded machine)

| Target | Seconds | Execs | New interesting | Failures |
| --- | --- | --- | --- | --- |
| `FuzzStringBuiltins` | 60 | 341,818 | 176 | 0 |
| `FuzzEnginesAgreeStatements` | 60 | 38,968 | 10 | 0 |
| `FuzzEnginesAgreeSource` | 60 | 1,537,930 | 519 | 0 |

## Mutation check

20 hand-applied mutants, one at a time, restored with `git checkout`. 18 were caught at once.
M11 and M13 survived and got tests (now caught): 20 of 20.

| # | Mutant | Caught by |
| --- | --- | --- |
| M1 | `replace` accepts an empty `old` | `TestStringBuiltinErrors` |
| M2 | `replace` with no match builds and charges a copy | `TestStringBuiltinsCharge` |
| M3 | `upper`/`lower` count a bad byte as 1, not 3 | `TestCaseLengthIsExact`, `FuzzStringBuiltins` seed |
| M4 | `upper`/`lower` charge nothing | `TestStringBuiltinsCharge`, `TestCaseLengthIsExact`, fuzz seeds |
| M5 | `join` counts one separator too few | `TestStringBuiltinsCharge`, fuzz seeds |
| M6 | `join` names the wrong index | `TestStringBuiltinErrors` |
| M7 | `slice` allows start > end | `TestStringBuiltinErrors` |
| M8 | `slice` refuses a cut at a character's end | `TestStringBuiltins`, fuzz seed |
| M9 | array `slice` undercharged by one element | `TestStringBuiltinsCharge` |
| M10 | `trim` charges an unchanged string | `TestStringBuiltinsCharge` |
| M11 | `sort` not stable (`slices.SortFunc`) | survived (Go's insertion sort is stable below 13 elements); now `TestSortIsStableOnLongArrays` |
| M12 | `sort` accepts mixed types | `TestCollectionBuiltinErrors` |
| M13 | `range` cap off by one | survived; now `TestRangeCapIsExact` |
| M14 | `range` charges half | `TestCollectionBuiltinsCharge` |
| M15 | `range(a, b)` swaps its arguments | `TestCollectionBuiltins` and two more |
| M16 | `parse_int` reports out of range as "not a decimal integer" | `TestCollectionBuiltinErrors` |
| M17 | `has` finds any key | `TestCollectionBuiltins` |
| M18 | `map` result not charged | `TestMapFilterCharge` |
| M19 | no tick per element | `TestHigherOrderBuiltinsTickSteps` |
| M20 | `filter` treats a non-boolean as false | `TestMapFilterReduceErrors` |

Not tried as non-equivalent: `range` testing `end < start` instead of `end <= start` gives the same
empty array.

## Known limits

- `sort`, `join`, `range`, `keys`, `values` and the string builtins tick no steps of their own and
  do not poll for cancellation, as `split` and `lines` do not. Their work is bounded by what they
  charge and by input the program already holds. The largest is a sort of a long array: n log n
  comparisons with no tick.
- With no `alloc_mb`, `join` and `replace` can still ask the host for a huge string, as `+` can.
  Only `range` has its own cap, because its input is two integers.
- `slice` counts bytes. A program that wants characters has no rune-aware builtin yet.
- `upper`/`lower` use Unicode simple case mapping: `ß` stays `ß`, and there is no locale.
- `contains` works on strings only, not on arrays.
- `has` uses the hash's 64-bit FNV key, as `h[k]` does.
- The roadmap asks for a benchmark of `map`/`filter`/`reduce` as builtins against an Arv prelude
  (03 §B1). It was not run.

## Verification runs (darwin/arm64)

| Command | Result |
| --- | --- |
| `go vet ./arv/evaluator ./arv/check ./e2e/` | clean |
| `go test -count=1 -timeout 30m ./arv/evaluator ./arv/check` | ok |
| `go test -tags arv_treewalk -count=1 -timeout 30m ./arv/evaluator ./arv/check` | ok |
| `go test -race -count=1 -timeout 30m ./arv/evaluator ./arv/check` | ok |
| `go test -count=1 -timeout 20m -run 'Engines\|Ergo' ./arv` (and with `-tags arv_treewalk`) | ok |
| `go test -count=1 -timeout 15m -run 'TestP10Builtins' ./e2e/` (and with `ARV_E2E_TAGS=arv_treewalk`) | ok |

## Docs to add (`docs/language.md`)

Paste after the paragraph on `http(req)`:

> **Strings.** `contains(s, sub)`, `starts_with(s, p)` and `ends_with(s, p)` are booleans.
> `replace(s, old, new)` replaces every `old`; an empty `old` is an error. `trim(s)` drops white
> space at both ends. `upper(s)` and `lower(s)` change case (Unicode, no locale).
> `join(xs, sep)` joins an array of strings; any other element is an error that names its index.
> `slice(x, start, end)` takes part of a string or an array, from `start` up to, not including,
> `end`. A string's indexes are bytes, as `len` counts them, and a cut inside a character is an
> error. Indexes must satisfy `0 <= start <= end <= len(x)`; there are no negative indexes.
>
> **Collections.** `keys(h)` and `values(h)` list a hash in its order: the order its keys were
> first set, or the JSON text's order. `has(h, k)` is true even when `h[k]` is nil. `sort(xs)`
> sorts all integers or all strings (by bytes), ascending and stable, into a new array.
> `range(n)` is `[0, ..., n-1]` and `range(a, b)` is `[a, ..., b-1]`, at most 16,777,216
> integers. `parse_int(s)` reads an optional sign and decimal digits in the 64-bit range;
> anything else is an error that `match` can catch.
>
> **map, filter, reduce.** `map(xs, f)` is the array of `f(x)`. `filter(xs, f)` keeps the
> elements for which `f(x)` is `true`; `f` must return a boolean. `reduce(xs, init, f)` folds
> with `f(acc, x)`. `f` can be a closure or a builtin, as in `map(names, upper)`. Each element
> counts one step, and the first error stops the walk.
>
> Every builtin result is charged to `alloc_mb` before it is built, so a call that would go over
> the limit builds nothing.

Then in the first paragraph's builtin list, add `contains`, `starts_with`, `ends_with`, `replace`,
`trim`, `upper`, `lower`, `join`, `slice`, `keys`, `values`, `has`, `sort`, `range`, `parse_int`,
`map`, `filter` and `reduce`.
