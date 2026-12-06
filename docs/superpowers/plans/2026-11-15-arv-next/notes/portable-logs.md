# Portable effect logs (log version 4)

Branch `t3/portable-effect-logs` (lane L4). A log recorded in one directory replays from any
other directory that has the same relative files. It holds no absolute path of the recording
machine for paths under the directory the run was recorded in.
Code: `arv/runtime/logpath.go` (the mapping), `arv/runtime/logfile.go` (version 4, header),
`arv/runtime/effectlog.go` (`SetCwd`, `Portable`, `RelPath`, `AbsPath`), `arv/logged.go`
(header, resume check), `arv/evaluator/spawncaps.go`, `arv/evaluator/effects.go` and
`arv/value/value.go` (`Capability.Rel`), `cmd/arv/main_log.go` (the warning).

## The problem

A version 3 log stored absolute paths in three places: the header's fs grants, the header's
`cwd`, and each `spawn` record (the request named the capability made absolute, and the result
held the child's canonical grants). Copied into another clone, the replay diverged at the first
spawn: `the log has spawn(... fs_read("/abs/A/examples/weather.txt")), the program asked for
spawn(... fs_read("/abs/B/examples/weather.txt"))`. The log also showed the recorder's home
path and user name.

## Design decisions

**Relative form.** A canonical path under the recording directory is stored as `.` (the
directory) or `./` and the rest. It always starts with `.`, so it is never taken for an
absolute path. A path outside the directory, including a sibling with a shared prefix (`/a/bc`
next to `/a/b`), stays absolute, as before.

**The directory is canonical.** Both sides use `runtime.LogCwd`: the working directory with
symlinks followed. So a run in `/tmp/x` and one in `/private/tmp/x` (macOS) are the same
directory, and a grant (always canonical) maps against a canonical base.

**What is mapped.**

- Header fs grants: `RelPath` when recorded; resolved by `arv.LogGrants` against the replaying
  directory.
- A spawn's result (the child's canonical grants): `RelPath` when recorded; resolved in
  `loggedCaps` before the existing checks (a valid capability, canonical, held by the parent).
- A spawn's request: an fs capability whose path the program wrote relative is named as the
  program wrote it, `fs_read("examples/weather.txt")`. `value.Capability` now keeps that text in
  `Rel`. I chose this over mapping the absolute path by prefix. With a prefix, a script that
  spells an absolute path under the recording directory would map to a relative name when
  recorded and stay absolute when replayed anywhere else, so it would diverge. With `Rel`, the
  request is the program's own text, which is the same wherever it runs. (`capabilitySize`
  grows from 32 to 48 bytes for the new field.)
- `read_file` and `write_file` requests are not mapped. Their argument is already what the
  program wrote: a relative path stays relative, and an absolute one is the script's own text.
- The header's `cwd` is gone. The header holds `cwd_sha256`, the SHA-256 of the canonical
  directory, or nothing if the recording could not tell its directory.

**Replay** resolves relative entries against its own directory. It serves every effect from the
log and touches nothing, so re-rooting is safe there. The warning is now `warning: the log was
recorded in another directory; relative paths resolve against <cwd>` (the recording directory
is not in the log to name). A version 3 log still prints the old warning with its path.

**Resume.** A resume continues live with the log's grants. Its relative paths, resolved in
another directory, would name that directory's files, where the run's earlier effects never
happened. So `arv.Run` refuses to resume an unfinished log in another directory (hash differs)
when the log holds a relative path (`Log.HasRelPaths`: a header fs grant or a spawn's child
grant). The error: `arv: this log was recorded in another directory; a resume runs live, so run
it from the directory it was recorded in (a replay works from any)`. It is checked before
anything runs, so the file is left as it was.

This is narrower than "refuse any other directory", on purpose. A log with no relative path
(only net or host grants, say) has nothing to re-root, and resuming it elsewhere already worked
in version 3. `TestP67HostResumeAfterSIGKILL` does exactly that. In such a resume `SetCwd` is
left empty, so a relative path hidden where `HasRelPaths` does not look (a scope written as a
`ref` or as `bytes`) fails to resolve at the spawn (`ErrNoBase`) and the run stops. It never
resolves against the wrong directory. A finished log given to `--resume` is a replay, and works
anywhere.

**Authority.** Nothing here can widen a grant (I2). A replay runs nothing live. A resume needs
the same grants as the log's header (`sameGrants`, unchanged), resolved in the same directory.
A child grant from the log must still be held by its parent. `AbsPath` accepts only a clean
local rest (`./a/b`). It refuses `./..`, `./a/../b`, `./a/./b`, `./a//b`, `./a/`, `./.`, and a
bare `d`. So a forged relative path cannot point outside the directory while looking like it is
inside. A relative grant in a header with no `cwd_sha256`, or in a version 3 log, is refused as
"not a canonical capability", as before.

**Version.** `LogVersion` is 4 and `MinLogVersion` is 3. Version 3 logs still replay and resume as
they did. `EffectLog.Portable` is false for them, so their spawn requests are named absolute and
nothing is resolved. A version 3 header with `cwd_sha256`, or a version 4 header with `cwd`, is
refused. Versions 1 and 2 are refused as before.

## Limits (known, not fixed here)

- **Error texts keep absolute paths.** A result is what the run saw: a denial
  (`capability denied: fs_read("/abs/A/notes.txt") ... (holds: [...])`) or an OS error that
  quotes a path is logged as it was. If an agent gets such a text as a tool result, it is in the
  next `llm` request too. Rewriting results would change what a replay prints. The fix belongs
  in the messages (name paths as written), not in the log.
- **Printing a capability** (`puts(fs_read("x"))`) shows the absolute path. That line differs
  between directories, so a replay elsewhere diverges at that `puts`.
- **A path the script writes absolute** stays absolute in the log. It is the script's own text.
- **The hash hides nothing from a guess.** Someone who guesses `/Users/name/repo` can check it
  against `cwd_sha256`. It only keeps the path out of plain sight.
- A spawn's request names a relative capability by its text, so `fs_read("x")` and
  `fs_read("./x")` are different requests. They come from different script text, so a replay of
  the same script still matches.

## Tests

- `arv/runtime/logpath_test.go`: `RelPath` and `AbsPath` cases (the directory itself, a shared
  prefix sibling `/a/b` vs `/a/bc`, the parent, root as cwd, `..` and unclean forms refused),
  `LogCwd` through a symlink, `ReadLog` of versions 3, 4 and 5 and the mixed headers,
  `FuzzAbsPath` (an accepted relative path resolves clean and under the base, and `RelPath`
  gives it back).
- `arv/portable_log_test.go`: what is stored, replay in another directory, forged relative
  paths refused (header and child, climbing out, unclean, bare, no directory, version 3), and
  resume (works where recorded, refused elsewhere even when only a child grant is relative,
  allowed elsewhere with no relative path).
- `e2e/portable_log_test.go` (`TestPortableLog*`): record in temp dir A, replay in temp dir B
  with byte-identical stdout, and again from an empty directory; resume in B refused with the
  file unchanged, resume in A works, resume through a symlink to A works; the log holds neither
  A (as given or canonical) nor `$HOME`; a version 3 fixture (`e2e/testdata/portable_v3`,
  recorded by the version 3 build, `@DIR@` in place of its directory, rechained by the test)
  replays in its directory and diverges elsewhere, as before.
- Updated: `TestP6MismatchedLogs` (the warning names the replay directory, not the recording
  one), `TestP6StructurallyBadLogs` (versions 1 and 2 are forged from a version 4 header),
  `TestLogRoundTrip`, `TestReadLogChecksStructure`, `TestReadLogRefusesAnEarlierVersion`.

## Verification runs

- `go test -count=1 ./arv/runtime/ ./arv/value/ ./cmd/arv/ ./examples/host ./arv/evaluator/`,
  and `./arv/evaluator/` with `-tags arv_treewalk`: pass.
- `go test -count=1 ./arv/`: pass. With `-tags arv_treewalk`, filtered to
  `TestPortableLog|TestForged|Replay|Resume|Spawn`: pass.
- `go test -count=1 -run 'TestP10HTTPRecordReplay|TestP67|TestP6|TestPortableLog|TestP84ReplayOn|TestP84StepsCut|TestP84ResumeOn' ./e2e/`: pass.
- Fuzz: `FuzzAbsPath` 40 s (found an unclean base, `/.`, now treated as no base; the input is
  kept in `arv/runtime/testdata/fuzz`), `FuzzReadLog` 30 s: pass.
- By hand: `examples/agent.arv` recorded in the repository root with `examples/standin`, replayed
  from a copy in another directory and from an unrelated directory: same output, and no home
  path in the log.

## Docs to add

For README.md, "Record, replay and resume", after the paragraph that ends "created with mode
0600":

> A log is portable. A path under the directory the run was recorded in is stored relative to
> it (`./examples/weather.txt`), and the header holds a hash of that directory, not the
> directory. So a log recorded at the root of one clone replays from any other clone, or from
> any directory, with the same output, and it does not show your home path. Paths outside that
> directory stay absolute. A replay in another directory warns: `warning: the log was recorded
> in another directory; relative paths resolve against <dir>`. `--resume` runs live, so it must
> run in the directory the log was recorded in when the log holds a relative path; elsewhere it
> is refused before anything runs. Error messages the run saw keep the paths they named. Logs
> from before this format (version 3) still replay and resume as they did.

docs/language.md, docs/invariants.md and SECURITY.md do not describe the log header or its
version, so they need no change. For the log format's own description (`runtime.LogRecord` and
`runtime.Header` doc comments, already updated), the summary is: the header holds `cwd_sha256`
instead of `cwd`; an fs grant under the recording directory, in the header or in a `spawn`
record's result, is written `.` or `./rest`; a `spawn` request names an fs capability as the
program wrote it when that was a relative path; the format is version 4, and version 3 is still
read.
