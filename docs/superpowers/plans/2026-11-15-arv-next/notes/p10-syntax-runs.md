# Phase 10 lane L1: tests, fuzzing and mutants

Companion to [p10-syntax.md](p10-syntax.md). All runs on darwin/arm64, Go 1.26.2, on a shared
machine (load average 18 to 170).

## Guarantees and the tests that hold them

| Guarantee | Tests |
| --- | --- |
| `else if` is the hand-written form: same print, same size, positions at the second `if`; one nesting level per link | `TestElseIfIsElseBlockWithIf`, `TestElseIfPositions`, `TestElseIfSyntaxErrors`, `TestNestingLimit/else_if_chain`, `FuzzDesugarEquivalence` (an `elif` node) |
| `while`: only `true` is true, body in the enclosing environment, value `nil`, errors at their node | `TestLoopCases`, `TestLoopErrorPositions`, `TestParseWhile`, `TestWhileSyntaxErrors`, `TestNestingLimit/while_*` |
| I4: `steps` and `timeout_ms` bound `while (true) {}` on both engines | `TestWhileTrueIsBounded`, e2e `TestP10SyntaxWhileTrueIsBounded` (options and `--steps`, `--timeout`) |
| `break` and `continue` leave every value position A1 lists, and nothing after them runs | `TestLoopCases` (let value, argument, `${}`, match arm and subject, nested block, operand, element, hash value, index, scope body and option, iterable, condition) |
| `for`: `continue` drops the element, `break` keeps what was collected | `TestLoopCases`, `TestAwaitForWithJumps` |
| Jumps never cross a function: parse errors with positions | `TestBreakAndContinueInsideLoops`, `TestBreakAndContinueOutsideLoops`, e2e `TestP10SyntaxJumpErrors`, `TestJumpOutsideLoopInHandBuiltTree` |
| `return` in a loop leaves the function | `TestLoopCases` (`return from while`, `return from for`) |
| `await for` awaits every task it collected; its scope waits for the rest (I2, I5) | `TestAwaitForWithJumps`, e2e `TestP10SyntaxAllForms` |
| Strings inside `${}`: one token, real positions, `\${` kept, no nesting, linear lexing | `TestStringLiteralsInsideInterpolation`, `TestInterpEnd`, `TestUnclosedInterpolationsLexLinearly`, `TestStringLiteralsInInterpolation`, `TestNestedInterpolationIsAnError`, `FuzzLexer` (a quote may sit only inside `${}`) |
| Both engines agree on values, errors, positions, steps and bytes (S1, S2, S4) | `TestLoopCasesAgreeOnBothEngines`, `TestNodesAreCompiled`, `TestCompiledProgramsNeverWalk`, the three `FuzzEnginesAgree*` targets |
| `arv check` searches the new forms and finds effects in loop bodies | `TestEverySyntaxFormIsSearched`, `TestNodeFieldsAreKnown`, e2e `TestP10SyntaxCheckAndReplay` |
| I7: effects inside loops are recorded and replayed | e2e `TestP10SyntaxCheckAndReplay` |

The generators: the expression generator (`arv/ergo_gen_test.go`) writes `else if` with its
expansion, `for` loops with `break` and `continue`, a `while` with both, and string literals with
`}`, `{ //` and `\${a}` inside `${...}`. Of the 200 fixed `TestEnginesAgreeProperty` seeds, 18
hold a `while`, 31 a `break` and 44 an `else if`. The statement generator
(`arv/engine_stmt_test.go`) writes counted `while` loops and `break` or `continue` wherever a loop
body allows them: 93 of its 150 fixed programs hold a `while`. `FuzzEnginesAgreeSource` seeds
every `loopCases` program.

## Fuzzing (foreground, 60 s each, 8 workers, load average 100 to 170)

| Target | Package | Seconds | Execs | Result |
| --- | --- | --- | --- | --- |
| `FuzzLexer` | `arv/lexer` | 60 | 4,156,797 | pass |
| `FuzzLexerNewAt` | `arv/lexer` | 60 | 6,209,100 | pass |
| `FuzzParser` | `arv/parser` | 60 | 1,701,935 | pass |
| `FuzzInterpolationParse` | `arv/parser` | 60 | 263,530 | pass |
| `FuzzEnginesAgreeSource` | `arv/evaluator` | 60 | 1,583,044 | pass |
| `FuzzEnginesAgree` | `arv` | 60 | 36,503 | pass |
| `FuzzEnginesAgreeStatements` | `arv` | 60 | 48,407 | pass |
| `FuzzDesugarEquivalence` | `arv` | 60 | 60,405 | pass |

`FuzzLexer`'s property said a string token holds no quote. It now allows a quote only inside a
`${...}`: the token must end where `stringEnd` says. Two seeds with the new forms were added.

## Mutation round

Each mutant was applied by a script, one at a time, and the file restored with `git checkout`
after its run. The evaluator mutants ran `go test -run 'TestLoop|TestWhile|TestAwaitFor|TestJump|TestReturn' ./arv/evaluator/`;
parser mutants `./arv/parser/`; lexer mutants `./arv/lexer/ ./arv/parser/`; the check mutant `./arv/check/`.

| # | Mutant | Caught by |
| --- | --- | --- |
| M1 | `abrupt` without `LoopJump` | `TestLoopErrorPositions`, `TestAwaitForWithJumps` |
| M2 | `for`: `continue` kept as a value | `TestLoopCases`, `TestAwaitForWithJumps` |
| M3 | `for`: `break` acts as `continue` | `TestLoopCases`, `TestAwaitForWithJumps` |
| M4 | `while`: `break` passed out of the loop | `TestLoopCases` |
| M5 | `while`: `continue` ends the loop | `TestLoopCases`, `TestWhileTrueIsBounded` |
| M6 | `while`: a condition error ignored | `TestLoopCases`, `TestLoopErrorPositions`, `TestWhileTrueIsBounded` |
| M7 | `match` binds a jump subject (the old `RETURN_VALUE` test) | **survived**; now `TestLoopCases` (`a jump in a match subject is never bound`) |
| M8 | tree-walker block does not stop at a jump | `TestLoopErrorPositions`, `TestAwaitForWithJumps` |
| M9 | compiled block does not stop at a jump | `TestLoopErrorPositions` |
| M10 | compiled `break` is `continue` | `TestWhileTrueIsBounded`, `TestJumpOutsideLoopInHandBuiltTree`; then `TestLoopCases` looped forever and was killed |
| M11 | `outOfLoop` lets a jump out as a value | `TestJumpOutsideLoopInHandBuiltTree` |
| M12 | parser: a loop body is not counted | `TestParseWhile`, `TestBreakAndContinueInsideLoops`, `...OutsideLoops` |
| M13 | parser: a `fn` keeps the outer loop count | `TestBreakAndContinueOutsideLoops` |
| M14 | parser: the `while` condition counts as inside the loop | `TestBreakAndContinueOutsideLoops` |
| M15 | parser: `else if` is no nesting level | `TestNestingLimit` |
| M16 | parser: the `else if` block placed at `else` | `TestElseIfPositions` |
| M17 | parser: nested interpolation allowed | `TestInterpolationSyntaxErrors`, `TestNestedInterpolationIsAnError` |
| M18 | lexer: `\${` not skipped by `stringEnd` | **survived**; now `TestStringLiteralsInsideInterpolation` (`"\${" + "}"`) |
| M19 | lexer: inner strings not skipped by `InterpEnd` | `TestStringLiteralsInsideInterpolation`, `TestInterpEnd`, `TestStringLiteralsInInterpolation` |
| M20 | lexer: `//` comments not skipped by `InterpEnd` | the same three, `TestInterpolationCommentBraces` |
| M21 | lexer: `openInterp` never set (quadratic lexing) | `TestUnclosedInterpolationsLexLinearly` |
| M22 | check: `while` body not searched | `TestEverySyntaxFormIsSearched` |

**Totals: 22 tried, 22 caught, 2 of them (M7, M18) after a test was added** (commit `0146d77`).
M7 survived because every use of a bound jump stops at `abrupt` again; only an arm that ignores
its value shows it. M18 survived because an escaped `${` read as an open one usually never closes,
and the fallback then ends the string at the same quote; only a later `}` shows it. M21 was first
invisible (same tokens, only slower), so its test lexes 200,000 open `${` against a 20 s bound;
linear lexing takes about 10 ms.

## Required runs

| Command | Result |
| --- | --- |
| `go vet` on every touched package, `gofmt -l arv e2e` | clean |
| `go test -race -timeout 20m ./arv/lexer/ ./arv/parser/ ./arv/ast/ ./arv/value/ ./arv/check/` | pass |
| `go test -race -timeout 30m ./arv/evaluator/` | pass (52 s) |
| `go test -timeout 25m ./arv/evaluator/ ./arv/parser/ ./arv/lexer/ ./arv/ast/ ./arv/value/` | pass |
| `go test -tags arv_treewalk -timeout 20m ./arv/evaluator/ ./arv/parser/ ./arv/lexer/ ./arv/check/` | pass |
| `go test -timeout 20m -run 'TestEnginesAgree\|TestDesugar' ./arv/` (and with `-tags arv_treewalk`) | pass |
| `go test -count=3 -timeout 15m -run 'TestP10Syntax' ./e2e/` | pass (both binaries in each case) |

Per the lane rules, `make test`, `make e2e` and whole-repo runs were left to CI.
