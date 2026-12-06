package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Portable effect logs (log version 4): a log recorded in one directory
// replays from any other with the same relative files, holds no absolute
// path of the directory it was recorded in, and resumes only there,
// since a resume runs live with the log's grants (I2, I7).

const portableProg = `let read = fn() { read_file("data/in.txt") };
let r = await spawn read() with [fs_read("data")];
puts(r);
puts("done")`

// portableDir makes a directory holding the program and its input.
func portableDir(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, "data", "in.txt"), "hello")
	mustWrite(t, filepath.Join(dir, "p.arv"), portableProg)
	return dir, filepath.Join(dir, "p.arv")
}

// portableRecorded records the program in a fresh directory A, from a
// relative script path and a relative grant, and returns A, the log and
// what the run printed.
func portableRecorded(t *testing.T) (string, []byte, string) {
	t.Helper()
	a, _ := portableDir(t)
	rec := logRun(t, a, "run", "--allow", "fs_read=data", "--record", "run.jsonl", "p.arv")
	if rec.code != 0 || rec.stdout != "hello\ndone\n" {
		t.Fatalf("record\n%s", rec)
	}
	log, err := os.ReadFile(filepath.Join(a, "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return a, log, rec.stdout
}

// The log holds neither the directory it was recorded in (as given, or
// canonical: a temp dir on macOS is under a symlink) nor $HOME.
func TestPortableLogHoldsNoAbsolutePath(t *testing.T) {
	t.Parallel()
	a, log, _ := portableRecorded(t)
	canon, err := filepath.EvalSymlinks(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{a, canon, os.Getenv("HOME")} {
		if p != "" && bytes.Contains(log, []byte(p)) {
			t.Errorf("the log holds %q:\n%s", p, log)
		}
	}
	for _, want := range []string{`"v":4`, `"cwd_sha256":"`, `"scope":"./data"`, `"fs_read(\"data\")"`, `["fs_read","./data"]`} {
		if !bytes.Contains(log, []byte(want)) {
			t.Errorf("the log lacks %s:\n%s", want, log)
		}
	}
	if bytes.Contains(log, []byte(`"cwd":`)) {
		t.Errorf("the log names its directory:\n%s", log)
	}
}

// Recorded in A, replayed in B (another directory with the same relative
// files): the same bytes out, a warning that B is another directory, and
// the grants named under B. Replayed from a directory with none of the
// files, it still works: a replay touches nothing.
func TestPortableLogReplaysElsewhere(t *testing.T) {
	t.Parallel()
	_, log, out := portableRecorded(t)
	b, _ := portableDir(t)
	mustWrite(t, filepath.Join(b, "run.jsonl"), string(log))
	rep := logRun(t, b, "run", "--replay", "run.jsonl", "p.arv")
	if rep.code != 0 || rep.stdout != out {
		t.Fatalf("replay in B\n%s", rep)
	}
	canonB, _ := filepath.EvalSymlinks(b)
	for _, want := range []string{"warning: the log was recorded in another directory; relative paths resolve against ",
		`replay: grants: fs_read("` + filepath.Join(canonB, "data") + `")`} {
		if !strings.Contains(rep.stderr, want) {
			t.Errorf("stderr lacks %q\n%s", want, rep)
		}
	}
	empty := t.TempDir()
	rep = logRun(t, empty, "run", "--replay", filepath.Join(b, "run.jsonl"), filepath.Join(b, "p.arv"))
	if rep.code != 0 || rep.stdout != out {
		t.Fatalf("replay in an empty directory\n%s", rep)
	}
}

// cutRun drops the log's last two lines (the last puts and the end): a
// run killed before it printed "done".
func cutRun(t *testing.T, log []byte) []byte {
	t.Helper()
	lines := bytes.SplitAfter(bytes.TrimSuffix(log, []byte("\n")), []byte("\n"))
	if len(lines) < 3 || !bytes.Contains(lines[len(lines)-2], []byte(`"done"`)) {
		t.Fatalf("unexpected log:\n%s", log)
	}
	return bytes.Join(lines[:len(lines)-2], nil)
}

// A resume runs live with the log's grants, so it must not resolve them
// under another directory: in B it is refused before anything runs, and
// the file is left as it was. In A it resumes, also through a symlink to
// A (the directory is compared canonical).
func TestPortableLogResumesOnlyWhereRecorded(t *testing.T) {
	t.Parallel()
	a, log, out := portableRecorded(t)
	cut := cutRun(t, log)
	b, _ := portableDir(t)
	mustWrite(t, filepath.Join(b, "run.jsonl"), string(cut))
	res := logRun(t, b, "run", "--allow", "fs_read=data", "--resume", "run.jsonl", "p.arv")
	if res.code != 1 || res.stdout != "" || !strings.Contains(res.stderr, "recorded in another directory; a resume runs live") {
		t.Fatalf("resume in B\n%s", res)
	}
	if got, _ := os.ReadFile(filepath.Join(b, "run.jsonl")); !bytes.Equal(got, cut) {
		t.Fatal("a refused resume changed the log")
	}

	mustWrite(t, filepath.Join(a, "run.jsonl"), string(cut))
	res = logRun(t, a, "run", "--allow", "fs_read=data", "--resume", "run.jsonl", "p.arv")
	if res.code != 0 || res.stdout != out || strings.Contains(res.stderr, "warning") {
		t.Fatalf("resume in A\n%s", res)
	}
	resumed, _ := os.ReadFile(filepath.Join(a, "run.jsonl"))
	if !bytes.HasPrefix(resumed, cut) || !bytes.Contains(resumed[len(cut):], []byte(`"done"`)) {
		t.Fatalf("the resume did not append the rest:\n%s", resumed)
	}

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(a, link); err != nil {
		t.Skip("no symlinks:", err)
	}
	mustWrite(t, filepath.Join(a, "run.jsonl"), string(cut))
	res = run(t, spec{args: []string{"run", "--allow", "fs_read=data", "--resume", "run.jsonl", "p.arv"}, dir: link, env: []string{"PWD=" + link}})
	if res.code != 0 || res.stdout != out {
		t.Fatalf("resume in A through a symlink\n%s", res)
	}
}

// A version 3 log (the format before this one) still replays as it did:
// from its own directory, and diverging elsewhere, since its paths are
// absolute. The fixture was recorded by the version 3 build; @DIR@ marks
// where it held the recording directory.
func TestPortableLogVersion3StillReplays(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	canon, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"prog.arv", "data.txt"} {
		src, err := os.ReadFile(filepath.Join("testdata", "portable_v3", f))
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(canon, f), string(src))
	}
	tmpl, err := os.ReadFile(filepath.Join("testdata", "portable_v3", "run.jsonl.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	log := rechain(bytes.ReplaceAll(tmpl, []byte("@DIR@"), []byte(canon)))
	mustWrite(t, filepath.Join(canon, "run.jsonl"), string(log))
	rep := logRun(t, canon, "run", "--replay", "run.jsonl", "prog.arv")
	if rep.code != 0 || rep.stdout != "hello from v3\n\n" || strings.Contains(rep.stderr, "warning") {
		t.Fatalf("a version 3 log in its own directory\n%s", rep)
	}
	other := t.TempDir()
	for _, f := range []string{"prog.arv", "data.txt"} {
		src, _ := os.ReadFile(filepath.Join(canon, f))
		mustWrite(t, filepath.Join(other, f), string(src))
	}
	rep = logRun(t, other, "run", "--replay", filepath.Join(canon, "run.jsonl"), "prog.arv")
	for _, want := range []string{"warning: the log was recorded in " + canon, "replay diverged at task root, effect 1"} {
		if !strings.Contains(rep.stderr, want) {
			t.Errorf("a version 3 log elsewhere: stderr lacks %q\n%s", want, rep)
		}
	}
	if rep.code != 1 {
		t.Fatalf("a version 3 log elsewhere\n%s", rep)
	}
}
