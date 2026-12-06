package arv

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
)

// Portable logs (version 4) through the embedding API: relative paths in
// a log are resolved against the replaying directory, never used to
// widen a task's grants (I2), and a forged relative path is refused like
// any other forged grant (I7).

const portableSrc = `let r = await spawn fn() { read_file("d/f.txt") }() with [fs_read("d")];
puts(r)`

// portableHere makes a directory holding d/f.txt, makes it the working
// directory, and returns it with the grant fs_read=d resolved there.
func portableHere(t *testing.T) (string, []runtime.Capability) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "d", "f.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	c, err := runtime.Parse("fs_read=d", dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, []runtime.Capability{c}
}

// The header's grant and the spawn's child grant are stored relative,
// and the spawn's request names the capability as the program wrote it.
func TestPortableLogStoresRelativePaths(t *testing.T) {
	dir, caps := portableHere(t)
	out, log, err := recordRun(t, portableSrc, Options{Caps: caps})
	if err != nil || out != "hi\n" {
		t.Fatalf("record: %q, %v", out, err)
	}
	canon, _ := filepath.EvalSymlinks(dir)
	if bytes.Contains(log, []byte(dir)) || bytes.Contains(log, []byte(canon)) {
		t.Fatalf("the log holds its directory:\n%s", log)
	}
	l, err := runtime.ReadLog(bytes.NewReader(log))
	if err != nil {
		t.Fatal(err)
	}
	if l.Version != runtime.LogVersion || l.Header.Cwd != "" || l.Header.CwdSHA256 != runtime.CwdSHA256(canon) ||
		len(l.Header.Grants) != 1 || l.Header.Grants[0].Scope != "./d" || !l.HasRelPaths() {
		t.Fatalf("header %+v", l.Header)
	}
	for _, want := range []string{`"req":["fs_read(\"d\")"]`, `"res":[["fs_read","./d"]]`} {
		if !bytes.Contains(log, []byte(want)) {
			t.Errorf("the log lacks %s:\n%s", want, log)
		}
	}
}

// A replay elsewhere resolves the log's relative grants there, and
// prints what the recording printed.
func TestPortableLogReplaysInAnotherDirectory(t *testing.T) {
	_, caps := portableHere(t)
	out, log, err := recordRun(t, portableSrc, Options{Caps: caps})
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	t.Chdir(other)
	l, _ := runtime.ReadLog(bytes.NewReader(log))
	got, err := LogGrants(l.Header)
	canon, _ := filepath.EvalSymlinks(other)
	if err != nil || len(got) != 1 || got[0].Scope != filepath.Join(canon, "d") {
		t.Fatalf("LogGrants elsewhere = %v, %v", got, err)
	}
	if replayed, err := replayRun(t, portableSrc, log); err != nil || replayed != out {
		t.Fatalf("replay elsewhere: %q, %v", replayed, err)
	}
}

// replaceIn edits the log's line holding old, then rechains it.
func replaceIn(t *testing.T, log []byte, old, new string) []byte {
	t.Helper()
	if !bytes.Contains(log, []byte(old)) {
		t.Fatalf("the log lacks %s:\n%s", old, log)
	}
	return forge(t, log, func(_ int, body []byte) []byte {
		return bytes.ReplaceAll(body, []byte(old), []byte(new))
	})
}

// A forged relative path that climbs out of the directory, or that is
// not clean, is refused, in the header and in a spawn's record; so is a
// relative path in a log that names no directory, or in a version 3 log.
func TestPortableLogRefusesForgedRelativePaths(t *testing.T) {
	_, caps := portableHere(t)
	_, log, err := recordRun(t, portableSrc, Options{Caps: caps})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name     string
		old, new string
		want     string
	}{
		{"header climbs out", `"scope":"./d"`, `"scope":"./d/../.."`, "header grants"},
		{"header unclean", `"scope":"./d"`, `"scope":"./d/"`, "header grants"},
		{"header neither", `"scope":"./d"`, `"scope":"d"`, "header grants"},
		{"child climbs out", `["fs_read","./d"]`, `["fs_read","./d/.."]`, "the log's grants for a spawn"},
		{"child outside", `["fs_read","./d"]`, `["fs_read","./e"]`, "which the task does not hold"},
		{"child bare", `["fs_read","./d"]`, `["fs_read","d"]`, "the log's grants for a spawn"},
	} {
		err := replayForged(t, portableSrc, replaceIn(t, log, tt.old, tt.new), Options{})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
	noDir := replaceIn(t, log, `"cwd_sha256":"`, `"started_x":"`)
	if _, err := runtime.ReadLog(bytes.NewReader(noDir)); err == nil {
		t.Fatal("an unknown header field was read")
	}
	h := runtime.CwdSHA256(runtime.LogCwd(mustWd(t)))
	noDir = replaceIn(t, log, `"cwd_sha256":"`+h+`",`, ``)
	if err := replayForged(t, portableSrc, noDir, Options{}); err == nil || !strings.Contains(err.Error(), "not a canonical capability") {
		t.Errorf("a relative grant with no directory: %v", err)
	}
	noDir = replaceIn(t, noDir, `"scope":"./d"`, `"scope":"`+caps[0].Scope+`"`)
	if err := replayForged(t, portableSrc, noDir, Options{}); err == nil || !strings.Contains(err.Error(), "cannot resolve it") {
		t.Errorf("a relative child grant with no directory: %v", err)
	}
	v3 := replaceIn(t, replaceIn(t, log, `"cwd_sha256":"`+h+`",`, ``), `{"v":4,`, `{"v":3,`)
	if err := replayForged(t, portableSrc, v3, Options{}); err == nil || !strings.Contains(err.Error(), "not a canonical capability") {
		t.Errorf("a relative grant in a version 3 log: %v", err)
	}
}

func mustWd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// A resume elsewhere of a log with a relative path is refused before it
// runs, even when the relative path is only a child's grant; one with
// none resumes as before. In its own directory it resumes.
func TestPortableLogResumeChecksTheDirectory(t *testing.T) {
	dir, caps := portableHere(t)
	out, log, err := recordRun(t, portableSrc, Options{Caps: caps})
	if err != nil {
		t.Fatal(err)
	}
	crashed := log[:bytes.LastIndex(log[:len(log)-1], []byte("\n"))+1] // no end line
	if got, _, err := resumeRun(t, portableSrc, crashed, caps); err != nil || got != out {
		t.Fatalf("resume where recorded: %q, %v", got, err)
	}
	t.Chdir(t.TempDir())
	if _, _, err := resumeRun(t, portableSrc, crashed, caps); err == nil || !strings.Contains(err.Error(), "recorded in another directory") {
		t.Fatalf("resume elsewhere: %v", err)
	}
	// The header's grant made absolute (as a host may grant), the child's
	// still relative: refused all the same.
	abs := replaceIn(t, crashed, `"scope":"./d"`, `"scope":"`+caps[0].Scope+`"`)
	if _, _, err := resumeRun(t, portableSrc, abs, caps); err == nil || !strings.Contains(err.Error(), "recorded in another directory") {
		t.Fatalf("resume elsewhere, relative child only: %v", err)
	}
	// No relative path at all: a resume elsewhere goes on, as a version 3
	// log's does.
	none := replaceIn(t, abs, `["fs_read","./d"]`, `["fs_read","`+caps[0].Scope+`"]`)
	none = replaceIn(t, none, `fs_read(\"d\")`, `fs_read(\"`+caps[0].Scope+`\")`)
	src := strings.Replace(portableSrc, `fs_read("d")`, `fs_read("`+caps[0].Scope+`")`, 1)
	src = strings.Replace(src, `read_file("d/f.txt")`, `read_file("`+filepath.Join(dir, "d", "f.txt")+`")`, 1)
	none = replaceIn(t, none, `"req":["d/f.txt"]`, `"req":["`+filepath.Join(dir, "d", "f.txt")+`"]`)
	if got, _, err := resumeRun(t, src, none, caps); err != nil || got != out {
		t.Fatalf("resume elsewhere with no relative path: %q, %v", got, err)
	}
}
