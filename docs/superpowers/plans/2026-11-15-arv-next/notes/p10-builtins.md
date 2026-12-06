# Phase 10, lane L2: pure string and collection builtins

Branch `t3/pure-string-collection-builtins`. The builtins from 01-phases.md, Phase 10 "Data",
"Strings" and "Collections", that the D5 and D6 demos need. Code: `arv/evaluator/strings.go`,
`arv/evaluator/collections.go`, `arv/evaluator/higher.go`, one `case` each in `applyFunction`
(`arv/evaluator/evaluator.go`), and the classification in `arv/check/builtins.go`.

## Design decisions

All of them are pure: no grant, no effect, nothing logged. Each one checks its argument count and
types first, in the existing message style (`split: want (STRING, STRING), got (...)`,
`lines: argument must be STRING, got ...`). Any value that is not the type asked for is refused
by type, so lane L3's `secret` is refused by every one of them with no extra code.

**Strings**

- `contains(s, sub)`, `starts_with(s, p)`, `ends_with(s, p)`: booleans. Every string contains,
  starts and ends with `""`.
- `replace(s, old, new)` replaces every non-overlapping `old`, left to right. An empty `old` is an
  error (`replace: old is empty`): Go would put `new` between every two characters, which nobody
  means, and `split` already refuses an empty separator.
- `trim(s)` removes leading and trailing Unicode white space (Go's `strings.TrimSpace`).
- `upper(s)`, `lower(s)`: Unicode simple case mapping (Go's `strings.ToUpper`/`ToLower`), no
  locale. A byte that is not valid UTF-8 becomes U+FFFD.
- `join(xs, sep)`: `xs` must be an array of strings. Another element is an error that names its
  index (`join: element 2 is INTEGER, want STRING`).
- `slice(x, start, end)` on a string or an array. **Bytes**, as `len` counts them. `0 <= start
  <= end <= len(x)` must hold, or it is an error (`slice: 0 <= start <= end <= 3 does not hold
  for start 0, end 4`): no clamping and no negative index from the end, as `xs[i]` out of bounds
  is an error. A string may not be cut inside the UTF-8 encoding of a character (`slice: index 1
  is inside the UTF-8 encoding of a character`). A byte that is not valid UTF-8 counts as a
  character of its own, so text that is not UTF-8 can still be cut at any byte.

**Collections and numbers**

- `keys(h)`, `values(h)`: arrays in the hash's order, the order its keys were first set
  (`value.Hash.Keys`), as `puts` prints it. Parsed JSON keeps the text's order. Note that `json`
  writes keys sorted, so `keys(parse_json(json(h)))` is sorted.
- `has(h, k)`: true even when the key is bound to nil (`h[k]` is nil both ways). The key must be
  hashable (`has: unusable as hash key: ARRAY`).
- `sort(xs)`: all integers or all strings, else an error naming the first element of another
  type. Ascending and stable (`slices.SortStableFunc`). Strings compare by bytes, the same on
  every machine. Returns a new array; `xs` is unchanged.
- `range(n)` is `[0, ..., n-1]`; `range(a, b)` is `[a, ..., b-1]`. Empty when the end is not past
  the start (`range(-3)` is `[]`). At most `maxRange` = 2^24 (16,777,216) integers, about 256 MiB
  charged; one more is an error before any charge. The count is computed in uint64, so
  `range(-9223372036854775808, 9223372036854775807)` is refused, not wrapped.
- `parse_int(s)`: an optional `+` or `-`, then ASCII decimal digits, in the int64 range. No
  spaces, underscores, `0x` or other digits. Errors are `runtime` errors that `match` catches:
  `parse_int: "4x" is not a decimal integer`, `parse_int: "9223372036854775808" is out of the
  integer range`. The input is quoted with `quoteClipped` (256 bytes at most), as `parse_json`
  quotes text.

**map, filter, reduce**

The brief asked for these only if a builtin could already call an Arv closure cleanly. It can: `ask`
and `agent` are `interpreterBuiltin`s that `applyFunction` runs on the interpreter, and `agent`
calls each tool with `applyFunction`. `map`, `filter` and `reduce` use the same path, so on both
engines the callback runs in the calling task, under its grants and budgets.

- `map(xs, f)`, `filter(xs, f)`, `reduce(xs, init, f)`. `f` is a closure or a builtin
  (`map(names, upper)` works). `reduce` calls `f(acc, x)` and returns `init` for an empty array.
- `filter` wants a BOOLEAN back (`filter: the function returned INTEGER for element 0, want
  BOOLEAN`). This is stricter than `if`, where anything but `true` is false: a callback that
  returns the wrong type is a bug worth reporting.
- Each element ticks one step before `f` runs, so a steps limit bounds the walk even when `f` is
  a builtin that evaluates no node.
- The first error stops the walk and is the result. It keeps its own position, inside `f`. A
  `return` in `f` leaves `f`, not the caller.
- The gate test lists them with `ask` and `agent` (`gatedInside`): no effect of their own, but a
  callback's effects go through the gate as any call's do. `arv check` treats them as pure: a
  closure's calls are searched where it is written, and an effect passed as a value
  (`map(urls, http_get)`) already gets the note "used as a value: what it needs is not statically
  known".

**Charges (alloc_mb)**

Every result is charged before it is built, so a refused call builds nothing.

| Builtin | Charge |
| --- | --- |
| `replace`, `upper`, `lower`, `join` | the exact bytes of the result, counted first. `upper("ɐ")` is 3 bytes from 2 |
| `trim`, string `slice` | `stringHeaderSize` (16): the bytes are shared with the input |
| `replace` with no match, `trim` of a trimmed string, `slice` of the whole string | nothing: the result is the input itself |
| array `slice`, `keys`, `values`, `sort`, `range`, `map` | 16 per element (`arrayElemSize`) |
| `filter` | 16 per input element (the most it can keep), as `lines` charges its most |
| `contains`, `starts_with`, `ends_with`, `has`, `parse_int`, `reduce` | nothing of their own |

`map`, `filter` and `reduce` callbacks are charged as any call (an environment and a binding per
argument). Sizes that could overflow an int64 (`replace`, `join`) are an error, not a wrap.
