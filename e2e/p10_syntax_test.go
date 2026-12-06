package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// p10SyntaxScript uses every Phase 10 control-flow form: else if, while,
// break and continue in for and while, a return out of a loop, await for
// with continue and break, and string literals inside ${...}.
const p10SyntaxScript = `let grade = fn(n) {
  if (n >= 90) { "a" } else if (n >= 80) { "b" } else if (n >= 70) { "c" } else { "f" }
};
let kept = for n in [95, 85, 40, 75, 100, 82] {
  if (n < 50) { continue };
  if (n == 100) { break };
  grade(n)
};
puts("${len(kept)} kept: ${kept[0] + ", " + kept[1] + ", " + kept[2]}");
let i = 0;
let sum = 0;
while (true) {
  let i = i + 1;
  if (i / 2 * 2 == i) { continue };
  if (i > 9) { break };
  let sum = sum + i
};
puts("sum of odd numbers below 10: ${sum}");
let first = fn(xs) { for x in xs { if (x > 2) { return x } }; -1 };
puts("first above 2: ${first([1, 3, 5])}");
let check = fn(u) { "ok " + u };
let done = scope { await for u in ["a", "skip", "b", "stop", "c"] {
  if (u == "skip") { continue };
  if (u == "stop") { break };
  spawn check(u)
} };
puts(done);
puts("${"}"} and \${literal}");
`

// The script, through both binaries, prints the same lines.
func TestP10SyntaxAllForms(t *testing.T) {
	t.Parallel()
	runEngineCases(t, []engineCase{
		{name: "every form", src: p10SyntaxScript, stdout: "3 kept: a, b, c\nsum of odd numbers below 10: 25\nfirst above 2: 3\n[ok a, ok b]\n} and ${literal}\n"},
	})
}

// I4: steps and timeout_ms, as scope options or flags, end while (true) {}
// on both engines with a budget error at the loop. In while (true) {} each
// turn ticks two nodes and cancellation is looked for every 256 ticks, so
// the place a timeout is noticed does not vary. (A turn of three nodes,
// while (true) { continue }, may be stopped at any of the three.)
func TestP10SyntaxWhileTrueIsBounded(t *testing.T) {
	t.Parallel()
	runEngineCases(t, []engineCase{
		{name: "scope steps", src: "scope (steps: 5000) {\n  while (true) {}\n}", err: "budget exceeded: steps (limit 5000)", at: "2:16"},
		{name: "steps flag", src: "let i = 0;\nwhile (true) { let i = i + 1 }", flags: []string{"--steps", "3000"}, err: "budget exceeded: steps (limit 3000)", at: "2:8"},
		{name: "scope timeout_ms", src: "scope (timeout_ms: 100) {\n  while (true) {}\n}", err: "budget exceeded: timeout (limit 100 ms)", at: "2:16"},
		{name: "timeout flag", src: "puts(1);\nwhile (true) {}", flags: []string{"--timeout", "200ms"}, stdout: "1\n", err: "budget exceeded: timeout (limit 200 ms)", at: "2:8"},
	})
}

// break and continue outside a loop body of their own function are parse
// errors, at the keyword; nothing runs.
func TestP10SyntaxJumpErrors(t *testing.T) {
	t.Parallel()
	runEngineCases(t, []engineCase{
		{name: "break at top level", src: "puts(1);\nbreak", err: "parse error: break outside a loop", at: "2:1"},
		{name: "continue in a fn in a loop", src: "for x in [1] {\n  fn() { continue }()\n}", err: "parse error: continue cannot leave the function it is in", at: "2:10"},
		{name: "nested interpolation", src: `puts("${ "a ${1}" }")`, err: "parse error: a string inside ${...} cannot hold ${...}; bind it with let first", at: "1:13"},
	})
}

// arv check finds the effects inside loop bodies, else if branches and
// ${...} with string literals, and the gate records and replays them.
func TestP10SyntaxCheckAndReplay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "notes.txt"), "hello\n")
	script := filepath.Join(dir, "loop.arv")
	mustWrite(t, script, `let i = 0;
while (i < 3) {
  let i = i + 1;
  if (i == 1) { continue } else if (i == 5) { break };
  puts(read_file("notes.txt") + "${i}")
};
for x in [1, 2] { if (x == 2) { break }; puts("${getenv("ARV_P10_NAME") + ", " + "end"}") }
`)
	check(t, spec{args: []string{"check", script}, dir: dir, stdout: "--allow fs_read=notes.txt\n--allow env=ARV_P10_NAME\n"})
	log := filepath.Join(dir, "run.log")
	rec := logRun(t, dir, "run", "--record", log, "--allow", "fs_read=notes.txt", "--allow", "env=ARV_P10_NAME", script)
	want := "hello\n2\nhello\n3\n, end\n"
	if rec.code != 0 || rec.stdout != want {
		t.Fatalf("record\n%s", rec)
	}
	rep := logRun(t, dir, "run", "--replay", log, script)
	if rep.code != 0 || rep.stdout != want || !strings.HasPrefix(rep.stderr, "replay: grants:") {
		t.Fatalf("replay\n%s", rep)
	}
}
