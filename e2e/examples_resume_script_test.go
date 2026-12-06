package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// D3's script and its shipped log.

var bodyHash = regexp.MustCompile(`sha256=[0-9a-f]{12}`)

// readmeBlock is the fenced block of examples/<demo>/README.md that
// starts with the line "$ cmd", without that line.
func readmeBlock(t *testing.T, demo, cmd string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "examples", demo, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "```\n$ "+cmd+"\n")
	block, _, ok2 := strings.Cut(rest, "```\n")
	if !ok || !ok2 {
		t.Fatalf("examples/%s/README.md has no block starting with $ %s", demo, cmd)
	}
	return block
}

// run.sh prints the transcript in the README. Body hashes are masked: they
// change whenever the request encoding does, and the test above checks
// what they show.
func TestExamplesResumeRunScript(t *testing.T) {
	if testing.Short() {
		t.Skip("builds arv and the stand-in again")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", filepath.Join("..", "examples", "resume", "run.sh"))
	var env []string
	for _, kv := range cleanEnv() {
		if !strings.HasPrefix(kv, "ARV_") && !strings.HasPrefix(kv, "ANTHROPIC_") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "WORK="+t.TempDir())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("run.sh: %v\n%s", err, out.String())
	}
	got := bodyHash.ReplaceAllString(out.String(), "sha256=H")
	want := bodyHash.ReplaceAllString(readmeBlock(t, "resume", "examples/resume/run.sh"), "sha256=H")
	if got != want {
		t.Fatalf("run.sh printed:\n%s\nthe README shows:\n%s", got, want)
	}
}

// logHeader is the part of a log's first line these tests look at.
type logHeader struct {
	Header struct {
		Cwd string `json:"cwd"`
	} `json:"header"`
}

// shippedLog checks that a demo's shipped log names no path of the
// machine that recorded it and holds no key, and returns its header's
// cwd.
func shippedLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"/Users/", "/home/", "sk-ant-", "sk-demo-", e2eKey} {
		if bytes.Contains(b, []byte(bad)) {
			t.Fatalf("%s holds %q", path, bad)
		}
	}
	first, _, _ := bytes.Cut(b, []byte("\n"))
	var h logHeader
	if err := json.Unmarshal(first, &h); err != nil || h.Header.Cwd == "" {
		t.Fatalf("%s: header %s: %v", path, first, err)
	}
	return h.Header.Cwd
}

// The shipped log replays offline with no key. A log stores an absolute
// cwd until lane L4 makes it relative; until then it replays only in
// /tmp/arv-record (record.sh), so this test skips.
func TestExamplesResumeShippedLog(t *testing.T) {
	t.Parallel()
	log, err := filepath.Abs(filepath.Join("..", "examples", "resume", "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if cwd := shippedLog(t, log); filepath.IsAbs(cwd) {
		t.Skipf("the log's cwd %q is absolute: it replays only there (record.sh)", cwd)
	}
	stage := resumeStage(t)
	rep := run(t, spec{dir: stage, args: []string{"run", "--replay", log, resumeScript}})
	if rep.code != 0 || !strings.HasPrefix(rep.stdout, "The longest outage was orders-db") {
		t.Fatalf("replay of the shipped log\n%s", rep)
	}
}
