# Triage bot (D5), data pull (D6) and string escapes

Branch `feat/examples`. These were built after the seven lanes merged, on top of their work.
Code: `examples/triage/`, `examples/datapull/`, `arv/lexer/lexer.go` (`stringEnd`),
`arv/parser/interp.go` (`unescape`, `escapes`). Tests: `e2e/examples_triage_test.go`,
`e2e/examples_datapull_test.go`, `arv/lexer/escape_test.go`, `arv/parser/escape_test.go`,
`e2e/pE_test.go`, `e2e/p81_check_test.go`.

## D5: triage bot

`triage.arv` reads the open issues of `golang/go`, skips pull requests, and labels each issue in
a task spawned `with [llm(model)]`. All the tasks share one `scope (tokens, usd_cents)`.

- **A task holds only the model.** An issue's text reaches the model, and the model's answer
  reaches the program, but a task can't fetch or write anything.
- **The reply is checked.** Any answer that isn't one of the four labels becomes
  `needs-triage`. The test's fixture has an issue that tells the model to answer `urgent-p0`.
- **The model is the stand-in.** This machine has no API key. `record.sh` runs the real GitHub
  API and `examples/standin` with `model.json` (keyword rules). The README says so.
- **The shipped log holds GitHub's text as it was** (about 250 KB), so its test checks only the
  header (version 4, `cwd_sha256`, no key) and that it replays.

## D6: data pull

`pull.arv` pages through `cli/cli`'s tags with a `secret_env("GITHUB_TOKEN")` token, keeps
`vX.Y.Z` tags and writes a CSV.

- **The token stays out of the log.** The `Authorization` header is logged as
  `{"secret":"sha256:..."}`. `record.sh` uses `GITHUB_TOKEN` or `gh auth token`, and deletes its
  output if the token appears in the log or on stdout.
- **Paging uses `for` and `break`** over `range(1, 21)`: it stops at the first empty page.
- **`scope (alloc_mb: 32, timeout_ms: 60000)`.** The e2e test serves 20 full pages and runs with
  `--alloc-mb 1`. The run stops with `budget exceeded: alloc`.
- **`arv check` can't name the host**, because the URL holds `str(n)`. It prints a note, and the
  header grants `net=api.github.com` by hand.
- Arrays have no `+`, so the pages are joined with `reduce(pages, [], fn(all, p) { reduce(p, all, push) })`.

## String escapes

The CSV needed `"\n"`. Before this, a backslash was kept as written, so `"\n"` was two
characters.

- `\n`, `\t`, `\r`, `\"` and `\\` are escapes. `\${` is still a literal `${`. Any other
  backslash stays as written (`"\q"` is `\q`), so old programs that used a lone backslash keep
  their meaning.
- The lexer's `stringEnd` steps over `\\` and `\"` as two-byte units, so `"a\"b"` is one
  string and `"\\"` ends at its last quote.
- The parser unescapes plain literals with `unescape` and interpolated pieces with the same
  `escapes` table. `"\\${v}"` is a backslash followed by `v`'s value, because `\\` is read first.
- One behavior change: a program whose string held `\\` or `\"` before now reads it differently.
  No example or test in the repository relied on the old reading, apart from the cases updated
  here (`TestInterpolationEscape`, `trim`'s cases, the fuzz oracle).

## Verification

- The unit tests of `arv/lexer`, `arv/parser` and `arv/evaluator` pass on both engines; the
  parser fuzz target ran for 60 s.
- `TestExamplesTriage*`, `TestExamplesDatapull*`, `TestPEInterpolation` and
  `TestP81ExamplesCheck` pass. The whole e2e suite is listed in the PR.
- The examples in `docs/language.md` print the same result on both engines.
