# Phase 10 `secret` values: mutation round, limits, docs to add

The second half of [p10-secret.md](p10-secret.md).

## Mutation check

30 hand-applied mutants, one at a time, each restored with `git checkout`. Each ran the secret
tests of `arv/value`, `arv/evaluator`, `arv/check` and `arv` (`-run` on `Secret` and the related
classification, codec and HTTP tests). 24 were caught at once. M11, M22 and M26 survived and got
tests (now caught). M7, M27 and M32 first did not compile and were rewritten to compile; all three
were then caught.

| # | Mutant | Caught by |
| --- | --- | --- |
| M1 | `Inspect` shows the text | `TestSecretHidesItsText`, `TestSecretBuiltins` |
| M2 | `InspectChecked` does not refuse a secret | `TestInspectCheckedRefusesASecret`, `TestSecretIsRefusedEverywhereButAHeader` |
| M3 | the codec writes the text | `TestSecretHidesItsText`, `TestSecretCodec`, `TestSecretIsLoggedAsItsHash` |
| M4 | a joined digest treats every part as an atom | `TestSecretReplayDivergesByDigest`, `TestSecretResumeReadsTheVariableAgain` |
| M5 | no length prefix in the framing | `TestJoinedSecretDigestNeedsNoText` |
| M6 | adjacent plain parts not merged | `TestJoinSecretCost`, `TestJoinedSecretDigestNeedsNoText` |
| M7 | plain bytes not charged in a join | `TestJoinSecretCost`, `TestSecretCharges` |
| M8 | `concatSize` charges 0 for a join | `TestSecretCharges` |
| M9 | `secret(s)` charges 0 | `TestSecretCharges` |
| M10 | `secret_env` needs no grant | `TestSecretBuiltins` |
| M11 | `secret_env` charges a part, not the text | survived; now `TestSecretIsLoggedAsItsHash` (the record's `charged`) |
| M12 | resume does not read the variable again | `TestSecretResumeReadsTheVariableAgain` |
| M13 | resume takes the variable without checking its hash | `TestSecretResumeReadsTheVariableAgain` |
| M15 | `==` on a secret compares identity | `TestSecretIsRefusedEverywhereButAHeader` |
| M17 | `json` has no secret case (generic error) | `TestSecretIsRefusedEverywhereButAHeader` |
| M18 | `ask` skips the model check | `TestSecretNeverReachesAModel` |
| M18b | `agent` checks only model and goal | `TestSecretNeverReachesAModel`, `TestSecretIsRefusedEverywhereButAHeader` |
| M19 | a tool result with a secret is not redacted | `TestSecretToolResultIsRefused` |
| M20 | `HoldsSecret` skips hash values | `TestInspectCheckedRefusesASecret`, `TestSecretToolResultIsRefused` |
| M21 | an unknown secret is sent as "" | `TestSecretResumeReadsTheVariableAgain` |
| M22 | host effects get secrets | survived; now `TestSecretNeverReachesAHostEffect` |
| M23 | upper-case hex digests decode | `TestSecretCodec` |
| M24 | a joined secret encodes as a result | `TestSecretCodec` |
| M26 | `puts`'s plain `Fn` prints a secret | survived; now `TestSecretPlainPutsRefuses` |
| M27 | `str` returns the generic error | `TestSecretIsRefusedEverywhereButAHeader` |
| M28 | the header sends the digest | `TestSecretHeaderIsSent`, `TestSecretCanBePassedAround` |
| M29 | `arv check`: wrong scope for `secret_env` | `TestSecretEnvNeeds` |
| M30 | `Reveal` drops plain parts | `TestJoinedSecretDigestNeedsNoText`, `TestSecretHeaderIsSent` |
| M31 | `puts` returns the generic error | `TestSecretIsRefusedEverywhereButAHeader` |
| M32 | a decoded secret knows "" as its text | `TestSecretCodec`, `TestSecretResumeReadsTheVariableAgain` |

Not tried, as equivalent: M14, reading the variable again in a plain replay too (a replay never
sends, so the text is never used), and M25, running the resume hook for any effect (only
`secret_env` returns a secret). M16 was the same change as M15 and was dropped.

## Known limits

- A server that echoes the token in its response puts it in the result, the output and the log, as
  any response. The secret covers what the program sends, not what it is sent back.
- `secret(s)` does not hide text that came from an effect: the log has it from that effect.
- The log holds the SHA-256 of each `secret_env` value. A short or guessable token can be found by
  hashing guesses. Real API tokens are long and random.
- `getenv("T")` on the same variable still logs it: the program chooses.
- A secret's length is visible in the `charged` field of its `secret_env` record (text bytes + 64).
- Joined secrets digest by parts, so `secret("ab")` and `secret("a") + "b"` log different
  digests. Each is stable across record, replay and resume, which is what the log needs.
- Go's own redirect rule decides whether `Authorization` follows a redirect: it goes to the same
  host and its subdomains (as for a string header). That host must still be granted.
- A secret cannot be a hash key or a JSON value, so a token cannot travel in a request body. A
  body secret (form-encoded tokens) would need its own sink rule.

## Verification runs (darwin/arm64, Go 1.26.2, a loaded shared machine)

| Command | Result |
| --- | --- |
| `go vet ./arv/value ./arv/evaluator ./arv/check ./arv ./e2e` | clean |
| `go test -timeout 30m ./arv/evaluator/ ./arv/value/ ./arv/check/` | ok |
| `go test -timeout 30m ./arv/` | ok (159 s) |
| `go test -tags arv_treewalk -run TestSecret ./arv/evaluator/` | ok |
| `go test -race -run 'Secret\|TestEveryBuiltin\|TestHTTP\|TestReplayOfHTTP\|TestCodec\|TestInspect\|TestHoldsSecret\|TestJoin\|TestReportedGrants\|TestAgent' ./arv/value/ ./arv/evaluator/ ./arv/check/ ./arv/` | ok |
| `go test -timeout 15m -run TestP10Secret ./e2e/` | ok |
| `ARV_E2E_TAGS=arv_treewalk go test -timeout 15m -run TestP10Secret ./e2e/` | ok |

The full race suite and the whole e2e suite were not run here (machine limits); CI runs them.

## Docs to add

**README, "Grants" table:** the `env` row becomes:

> | `env` | a variable name, read by `getenv` or `secret_env` | `--allow env=HOME` |

**README, after the `env=HOME` example block, a new subsection:**

> ### Secrets
>
> `secret_env("GITHUB_TOKEN")` reads a variable, like `getenv`, under the same `env` grant, and
> returns a secret. `secret(s)` makes a secret from a string you already hold. `"Bearer " + t`
> with a secret gives a secret. A secret can be passed to functions and tasks and kept in arrays
> and hashes. Its text goes to one place only: a header value in `http(req)`. `puts`, `str`,
> `"${t}"`, `json`, `==`, `len` and the other string builtins refuse it, and so do `write_file`,
> `error`, the request's `url` and `body`, and host effects. `ask` and `agent` refuse a prompt or
> goal that holds one, and a tool that returns one gives the model an error result instead. The
> log stores its SHA-256, never its text. If `s` came from an effect (`getenv`, `read_file`,
> `http`), its text is in the log already: read tokens with `secret_env`.

**README, "HTTP requests": the last sentence** ("The log records the whole request, so an
`Authorization` token is in it.") becomes:

> The log records the whole request. A header value that is a secret (`secret_env`) is logged as
> its SHA-256, so `{"Authorization": "Bearer " + secret_env("TOKEN")}` keeps the token out of the
> log; a plain string header is logged as written.

**README, "Knowing the grants before running":** in the list of calls it looks at, add
`secret_env` after `getenv`.

**README, "Record, replay and resume":** the sentence "The log can hold secrets, such as `getenv`
values and `http` headers, so it is created with mode 0600." becomes:

> The log can hold secrets, such as `getenv` values, file contents and plain `http` headers, so it
> is created with mode 0600. Values read with `secret_env` are logged as their SHA-256 only. A
> replay does not need them: the requests they reach are replayed too. A resumed run reads the
> variable again; if it no longer has the recorded value, a live request that would send it fails
> with kind `replay` and sends nothing.

**docs/language.md, the builtins sentence:** after `` `http(req)` (an HTTP request), `` add
`` `secret_env(name)` and `secret(s)` (secrets: only an `http` header sends their text), ``.
