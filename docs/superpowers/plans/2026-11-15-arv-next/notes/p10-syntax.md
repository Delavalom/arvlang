# Phase 10 lane L1: control-flow syntax

Branch `t3/arv-p10-control-flow-syntax`, from `feat/examples` (b2bfc5e). The demo scripts need
`else if`, `while`, `break`, `continue` and string literals inside `${...}`. None existed: `else if`
was a parse error, and a quote inside `${` ended the string.
Code: `arv/lexer/lexer.go` (`readString`, `stringEnd`, `InterpEnd`), `arv/parser/loops.go`,
`arv/parser/parsing_functions.go` (`parseElseIf`), `arv/parser/interp.go`, `arv/ast/while.go`,
`arv/value/value.go` (`LoopJump`), `arv/evaluator/loops.go` (`forEach`, `whileLoop`),
`arv/evaluator/compile_flow.go`, `arv/check/walk.go`. Runs and mutants: [p10-syntax-runs.md](p10-syntax-runs.md).

## Design decisions

**`else if`** is desugared in the parser, as phase pE desugared `&&`, `||` and `.field`.
`else if (c) { x }` becomes `else { if (c) { x } }`. The new block and its statement carry the
second `if`'s token, so the tree, its `ast.Size` and every position are those of the hand-written
form. An error inside the nested `if` points into it. Each `else if` is one nesting level
(`parser.MaxNesting`), as a written block is, so a chain of 10,001 is one nesting error, not a Go
stack overflow.

**`while (cond) { body }`.**

- Only `true` counts as true, as in `if`. `while (1) { ... }` never runs its body.
- The body runs in the enclosing environment, as an `if` block does. Arv has no assignment, so this
  is what makes a loop useful: `let i = 0; while (i < 3) { let i = i + 1 }` ends with `i == 3`. A
  `for` body still gets a fresh environment per element.
- Its value is `nil`.
- Each turn evaluates the condition and the body through `Eval` (tree-walker) or `exec`
  (compiled), so each turn ticks `steps` and looks for cancellation (every 256 ticks, as any code
  does). `steps` and `timeout_ms` end `while (true) {}` on both engines with a `budget` error.
- `whileLoop` is shared by both engines, as `forEach` is for `for`. Both engines tick the same nodes.

**`break` and `continue`** are statements, like `return`. At run time each is a `value.LoopJump`
(two shared values, `BREAK` and `CONTINUE`). `abrupt` is now true for an error, a return or a
jump. Every value position already checks `abrupt` (roadmap A1), so a jump leaves a nested block,
an `if`, a `let` value, a call argument, an operand, an element, a key, an index, a `${...}`, a
scope option or a scope body, and nothing to its right runs. A `match` does not match a jump
(`leaving`): an arm never binds one.

- In `for`, `continue` leaves that element out of the result, and `break` stops the loop. The
  result is the array of values collected so far. The iterable is not inside the loop: a jump there
  leaves the next loop out.
- In `while`, `continue` goes on to the next test, and `break` ends the loop with `nil`. The
  condition is not inside the loop either.
- `return` inside a loop still leaves the function.

**Where `break` may stand: a parse-time rule.** The parser counts the loop bodies around each
point in the current function. A function literal starts again at zero. Outside every loop body
of its own function, `break` and `continue` are parse errors at the keyword:

- `break outside a loop (at 1:1)`
- `continue cannot leave the function it is in (at 2:10)` (a loop is around the `fn`, but not
  inside it)

A parse-time error is better than a run-time one here: it has a position, it is reported before
any effect runs, and it never depends on which branch ran. It also means a jump never reaches a
function's end or the program's end at run time. If a tree built by hand (not by the parser) does
that, `outOfLoop` turns the jump into a runtime error, `break outside a loop`, so it never becomes
a value.

**`await for` with jumps.** `await for u in us { if (...) { continue }; spawn f(u) }` collects one
task per element it did not skip, and awaits each. On `break` it awaits the tasks collected so
far. A task spawned in the same turn as a later `break` (`let t = spawn f(u); if (c) { break }; t`)
is not in the array, so `await` does not wait for it. Its scope still waits for it to end, as for
any task not awaited (structured concurrency): its output and its failure are not lost.

**String literals inside `${...}`.** The lexer ends a string at the quote after the `}` that
closes each `${`, not at its first quote, so `"${join(xs, ", ")}"` is one token.

- `lexer.InterpEnd` finds that `}`. It skips string literals (each to its next quote) and `//`
  comments (to the end of the line). Braces inside either do not count. The parser uses the same
  function, so lexer and parser always agree on where `${` ends.
- `\${` stays a literal `${`, outside and inside the inner string.
- **No nested interpolation.** A string inside `${...}` may not hold `${` of its own:
  `a string inside ${...} cannot hold ${...}; bind it with let first (at 1:8)`. Bind the inner
  string with `let` first. One level keeps the scan linear: each `${` is scanned once and its
  expression lexed once. Nested strings would rescan each level, quadratic in the nesting depth.
- A `${` that never closes: the string ends at its first quote, as before, and the parser reports
  `unterminated ${ in string`. From then on that lexer ends every string at its first quote. One
  scan to the end of the input per string would make lexing quadratic. The program already has a
  parse error, so later errors may be extra noise. 200,000 open `${` lex in about 10 ms.
- Before this change no valid program had a quote inside an open `${`, so no program that used to
  parse changes meaning.

**New keywords.** `while`, `break` and `continue` can no longer be names. No example, test
program or e2e script used them.

## Known limits

- No `break` with a value, and no labels: `break` leaves the innermost loop only.
- A body that allocates (a `let` of an array) charges `alloc_mb` each turn, as a `for` body
  does; nothing is given back, so a long loop can run out of `alloc_mb`.
- Where a timeout is noticed depends on timing when a turn's node count does not divide 256: the
  error may point at the condition or into the body, and one run on each engine may name different
  places (seen in `while (true) { continue }`: 2:14 and 2:8). Steps errors are exact on both.
  This is the existing timing behaviour of every loop, not new to `while`.
- A string inside `${...}` cannot interpolate. Bind it with `let` first.
- A `${` left open makes later strings in that file end at their first quote, so a second error
  may follow the first.

## Docs to add

For `docs/language.md`, after the sentence on `for x in xs { ... }` (paste as is):

> `if (a) { ... } else if (b) { ... } else { ... }` takes any number of `else if`; it means
> `else { if (b) { ... } }`. `while (cond) { body }` runs `body` as long as `cond` is `true` (as in
> `if`, only `true` counts) and is `nil`. The body runs in the enclosing scope, as an `if` block
> does, so `let i = 0; while (i < 3) { let i = i + 1 }` counts to 3. Each turn counts against
> `steps` and stops at `timeout_ms`, so `while (true) {}` ends when its budget does.
> `break` leaves the innermost `for` or `while`; `continue` goes on with its next turn. In a `for`,
> `continue` leaves that element out of the result and `break` keeps what was collected:
> `for x in [1, 2, 3, 4] { if (x == 2) { continue }; if (x == 4) { break }; x }` is `[1, 3]`. Both
> leave from any value position, as `return` does, but never cross a function: outside a loop of
> their own function they are parse errors. `while`, `break` and `continue` are keywords.

And replace "each `${...}` holds an expression (no string literals inside it)" with:

> each `${...}` holds an expression, which may hold string literals
> (`"${join(xs, ", ")}"`) but not another `${...}` inside them

`join` is another lane's builtin; the example works once it lands.
