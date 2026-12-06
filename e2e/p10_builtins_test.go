package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Phase 10, lane L2: the pure string and collection builtins through the
// real binary. The script is the D6 demo's last step in small: read JSON,
// transform it, write a CSV.

const p10Issues = `[
  {"number": 3, "title": "Crash, on start", "labels": ["bug"]},
  {"number": 1, "title": "  Docs typo ", "labels": []},
  {"number": 2, "title": "Add CSV", "labels": ["feature", "good first issue"]}
]`

// Arv strings have no escapes: nl holds a real newline.
const p10CSV = `let nl = "
";
let issues = parse_json(read_file("issues.json"));
let field = fn(s) { replace(trim(s), ",", ";") };
let row = fn(i) { join([str(i.number), field(i.title), upper(join(i.labels, "|"))], ",") };
let header = join(keys(issues[0]), ",");
let rows = reduce(sort(map(issues, row)), [header], fn(acc, r) { push(acc, r) });
write_file("out.csv", join(rows, nl) + nl);
puts(len(rows) - 1);
puts(reduce(map(issues, fn(i) { len(i.labels) }), 0, fn(a, n) { a + n }));
puts(filter(map(issues, fn(i) { i.title }), fn(t) { starts_with(trim(lower(t)), "docs") }));
puts(parse_int(slice("id-42", 3, 5)) + 1);
puts(range(3));
puts(match parse_int("4x") { ok(n) => n, err(e) => e.message });
`

const p10CSVWant = "number,title,labels\n1,Docs typo,\n2,Add CSV,FEATURE|GOOD FIRST ISSUE\n3,Crash; on start,BUG\n"

const p10CSVStdout = "3\n3\n[  Docs typo ]\n43\n[0, 1, 2]\nparse_int: \"4x\" is not a decimal integer\n"

// The CSV script runs with only its two file grants, writes the CSV, and
// arv check names exactly those grants: the new builtins need none.
func TestP10BuiltinsCSV(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "issues.json"), p10Issues)
	script := filepath.Join(dir, "main.arv")
	mustWrite(t, script, p10CSV)
	res := logRun(t, dir, "run", "--allow", "fs_read=issues.json", "--allow", "fs_write=out.csv", script)
	if res.code != 0 || res.stdout != p10CSVStdout || res.stderr != "" {
		t.Fatalf("%s", res)
	}
	assertFile(t, filepath.Join(dir, "out.csv"), p10CSVWant)
	chk := logRun(t, dir, "check", script)
	if want := "--allow fs_read=issues.json\n--allow fs_write=out.csv\n"; chk.code != 0 || chk.stdout != want {
		t.Fatalf("check: want %q\n%s", want, chk)
	}
}

// I7: a recorded run replays to the same output with no grant and no file
// read or written: the builtins are pure, so only the effects are logged.
func TestP10BuiltinsRecordReplay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "issues.json"), p10Issues)
	script := filepath.Join(dir, "main.arv")
	mustWrite(t, script, p10CSV)
	log := filepath.Join(dir, "run.jsonl")
	rec := logRun(t, dir, "run", "--record", log, "--allow", "fs_read=issues.json", "--allow", "fs_write=out.csv", script)
	if rec.code != 0 || rec.stdout != p10CSVStdout {
		t.Fatalf("record\n%s", rec)
	}
	for _, f := range []string{"issues.json", "out.csv"} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	rep := logRun(t, dir, "run", "--replay", log, script)
	if rep.code != 0 || rep.stdout != rec.stdout {
		t.Fatalf("replay\n%s", rep)
	}
	assertAbsent(t, filepath.Join(dir, "out.csv"))
}

// I6: range is charged before it is built. Under --alloc-mb a large range
// fails on the budget; with no limit, a huge one fails on range's own cap.
// Neither reaches for the memory it names.
func TestP10BuiltinsRangeIsBounded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "main.arv")
	mustWrite(t, script, `puts(len(range(10000000)));`)
	res := logRun(t, dir, "run", "--alloc-mb", "1", script)
	if res.code != 1 || !strings.Contains(res.stderr, "budget exceeded: alloc (limit 1048576 bytes)") {
		t.Fatalf("%s", res)
	}
	mustWrite(t, script, `puts(len(range(1099511627776)));`)
	res = logRun(t, dir, "run", script)
	if res.code != 1 || !strings.Contains(res.stderr, "range: 1099511627776 integers is more than the most one range makes, 16777216") {
		t.Fatalf("%s", res)
	}
}
