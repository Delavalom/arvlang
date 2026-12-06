# Phase 10: `secret` values

Branch `t3/arv-p10-secret-values`. The "Secrets" item of 01-phases.md, Phase 10. A program can send
a token in a header without it reaching the log, the output or a model.
Code: `arv/value/secret.go`, the codec (`arv/value/codec.go`), `arv/evaluator/secret.go`, the
header sink in `arv/evaluator/httpreq.go`, the resume hook in `arv/evaluator/gate.go`.
Paste-ready docs: [p10-secret-docs.md](p10-secret-docs.md).

## Design decisions

**The value.** `value.Secret` (type `SECRET`) is not a `STRING`, so every string builtin refuses it by
type: `len`, `split`, `lines`, and whatever lane L2 adds, with no change there. `Inspect` is
`<secret>`, never the text.

**`secret_env(name)`** (effect `secret_env`, needs `env(name)`). Like `getenv`, but its result is a
secret and the log stores `{"secret":"sha256:<hex>"}`, the SHA-256 of the text. `arv check`
classifies it with `getenv`'s rule, so it prints `--allow env=NAME`. It charges the text plus one
part (64 bytes); the record's `charged` holds that, so a replay charges the same without the text.
It exists because `secret(getenv("T"))` has already logged the text through `getenv`.

**`secret(s)`** (pure). Wraps a string in hand, sharing its bytes; it costs one part. A secret is
returned as itself. If `s` came from an effect, its text is in the log already.

**`+`.** A string and a secret, either order, or two secrets, give a secret. This is the change from
the brief: a replay knows only the hash of what `secret_env` returned, so it cannot hash
`"Bearer " + token`. A secret is therefore a list of parts: plain strings and atoms (a hash and,
when known, the text). `+` joins the lists and merges adjacent plain parts. Its digest is:

- one atom: the SHA-256 of its text (what `secret_env` logs, checkable with `shasum -a 256`);
- otherwise: SHA-256 over `arv-secret-v1`, then per part `p` + 8-byte length + bytes or `h` +
  the atom's hash. The length prefix keeps a plain part from posing as an atom (tested).

A replay computes the same digest from the same program. The join is charged before it is built
(`value.JoinSecretCost`): 64 per part of the result plus every plain byte. Both engines share the
code (`concatSize`, `evalInfixExpression`).

**The sink.** Only a header value in `http(req)` sends the text. `http_get` takes no headers. The
request goes out with the text; the log's request has the header as `{"secret":"sha256:…"}`, so a
replay compares by digest. Header checks (CR, LF, size) apply to the text; their errors name the
header, not the value.

**Refusals.** Each error names the place, never the value:

- `puts`, `str` and `${…}`: `puts: a secret cannot be shown, compared or turned into text`.
  `value.InspectChecked` refuses a secret anywhere in a value, so arrays and hashes are covered.
- `json`, a secret at any depth: the same message with `json:`.
- `==`, `!=`, `<`, `>`: refused, so a program cannot probe a secret with guesses. `-s`, `s[i]`,
  `{s: 1}` and `s + 1` fail as for any other non-string.
- `write_file`, `error`, the http `url`, `method` and `body`, `http_get`, `getenv`, `secret_env`:
  refused by type (`must be STRING, got SECRET`).
- `ask` and `agent`: a secret anywhere in an argument (prompt, goal, tools, descriptions) gives
  `ask: a secret is never sent to a model` before any model call or check.
- A tool whose result holds a secret: the model gets the error result
  `secret refused: a tool result cannot hold a secret`, naming no value as `DeniedError.Redacted`
  does. The agent goes on.
- A host effect (Phase 8.2): a secret in any argument is refused before `Scope` or `Fn` runs. Host
  code is Go and could read the text.

**Passing around** is allowed: `let`, arrays, hashes, function arguments and results, `spawn`
arguments, `await` results. `EncodeRequest` writes a secret as its digest wherever it appears.

**Replay.** A replayed `secret_env` is a secret whose text is unknown. Every request it reaches is
replayed from the log and compared by digest. A request the log does not have diverges, as any
other effect does; the message shows digests only.

**Resume.** After the switch to live, a request needs the text. When a resumed run replays
`secret_env`, it reads the variable again (`relearn`, under the same grant). If the SHA-256
matches the log, the secret has its text. If the variable is unset or changed, the secret stays
unknown, and a live request that sends it fails with kind `replay`: `http: header "Authorization"
holds a secret this run knows only the hash of …`. Nothing is sent. The error never prints the new
value.

**Codec.** `Encode` writes an atom as `{"secret":"sha256:<64 lowercase hex>"}` and refuses a joined
secret (no effect returns one). `EncodeRequest` writes any secret as its digest. `Decode` accepts
exactly that form and returns a secret of unknown text.

## Guarantees and the tests that hold them

| Guarantee | Tests |
| --- | --- |
| The text is never in `Inspect`, the codec, a request encoding or an error | `TestSecretHidesItsText`, `TestSecretIsRefusedEverywhereButAHeader` |
| Printing, encoding, comparing, measuring, writing a secret is refused | `TestSecretIsRefusedEverywhereButAHeader`, `TestInspectCheckedRefusesASecret`, `TestSecretPlainPutsRefuses`, e2e `TestP10SecretRefusals` |
| The header is the sink; the server gets the text | `TestSecretHeaderIsSent`, `TestSecretCanBePassedAround`, e2e `TestP10SecretHeaderNotLogged` |
| I3: `env(name)` before reading; a denial names the variable only | `TestSecretBuiltins`, e2e `TestP10SecretRefusals` |
| I3: `Authorization` does not follow a 307/308 to another host | e2e `TestP10SecretRedirectDropsTheHeader` |
| I7: logged as hashes; replay is offline with the variable unset | `TestSecretIsLoggedAsItsHash`, e2e `TestP10SecretHeaderNotLogged` |
| I7: a changed request diverges, showing digests | `TestSecretReplayDivergesByDigest` |
| A join's digest needs no text; framing has no collision | `TestJoinedSecretDigestNeedsNoText` |
| Resume re-reads the variable; a changed one fails without sending | `TestSecretResumeReadsTheVariableAgain`, e2e `TestP10SecretResume` |
| Models never see it: prompts refused, tool results redacted | `TestSecretNeverReachesAModel`, `TestSecretToolResultIsRefused`, e2e `TestP10SecretNeverReachesAModel` |
| Host effects never see it | `TestSecretNeverReachesAHostEffect` |
| I6: charged before built; `secret_env`'s charge is logged | `TestSecretCharges`, `TestJoinSecretCost`, `TestSecretIsLoggedAsItsHash` |
| Codec round trip; bad digests refused | `TestSecretCodec`, `FuzzCodecRoundTrip`, `FuzzDecode` (secret seeds) |
| Classification (gate, `arv check`) and check soundness | `TestEveryBuiltinIsPureOrAnEffect`, `TestEveryBuiltinIsClassified`, `TestSecretEnvNeeds`, `TestReportedGrantsSufficeAndAreNeeded` (new `secret_env` leaf), e2e `TestP10SecretCheck` |
| Both engines agree | `TestSecretEnginesAgree`; e2e under `ARV_E2E_TAGS=arv_treewalk` |

The canary token is checked absent from stdout, stderr, the log file and every model request body.

## Fuzzing (foreground, darwin/arm64, loaded machine)

| Target | Seconds | Execs | New interesting | Failures |
| --- | --- | --- | --- | --- |
| `FuzzCodecRoundTrip` (secret leaves added) | 45 | 2,079,470 | 250 | 0 |
| `FuzzDecode` (secret seeds added) | 45 | 424,551 | 10 | 0 |
| `FuzzHTTPRequestHeaders` | 30 | 828,419 | 136 | 0 |

The first `FuzzDecode` run ended `FAIL` with no failing input saved and no message kept (the output
was cut to its last lines). Two more 45 s runs passed. A crash of a fuzz worker under load is the
likely cause; it is noted, not explained.

## Docs to add

The paste-ready text for `README.md` and `docs/language.md` is in
[p10-secret-docs.md](p10-secret-docs.md), with the mutation round, the known limits and the
verification runs (the note is split to stay under the commit hook's size limit).
