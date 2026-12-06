package e2e

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// D3 (04-proof-of-value.md §1): examples/resume, a research agent killed
// with SIGKILL in the middle of a run and resumed from its log. The model
// is examples/standin; it logs every request it gets and holds one, so
// the kill lands while that call is in flight. Built on
// p67_resume_test.go.

// resumeGrants are the grants of examples/resume/run.sh.
var resumeGrants = []string{"--allow", "llm=anthropic:claude-sonnet-5-5", "--allow", "tool=list_sources",
	"--allow", "tool=read_source", "--allow", "fs_read=examples/resume/sources"}

const resumeScript = "examples/resume/research.arv"

var (
	standinOnce sync.Once
	standinBin  string
	standinErr  error
)

// buildStandin builds examples/standin once, next to the suite's arv.
func buildStandin(t *testing.T) string {
	t.Helper()
	standinOnce.Do(func() {
		standinBin = filepath.Join(filepath.Dir(arvBin), "standin")
		build := exec.Command("go", "build", "-o", standinBin, "github.com/delavalom/arvlang/examples/standin")
		build.Env = cleanEnv()
		out, err := build.CombinedOutput()
		if err != nil {
			standinErr = err
			standinBin = string(out)
		}
	})
	if standinErr != nil {
		t.Fatalf("building the stand-in: %v\n%s", standinErr, standinBin)
	}
	return standinBin
}

// standin is one running stand-in model and the file it logs requests to.
type standin struct{ url, log string }

// startStandin runs the stand-in on rules; hang > 0 holds that request.
func startStandin(t *testing.T, rules string, hang int) *standin {
	t.Helper()
	s := &standin{log: filepath.Join(t.TempDir(), "requests.log")}
	args := []string{"-rules", rules, "-log", s.log}
	if hang > 0 {
		args = append(args, "-hang", strconv.Itoa(hang))
	}
	cmd := exec.Command(buildStandin(t), args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	s.url = strings.TrimPrefix(strings.TrimSpace(line), "ARV_ANTHROPIC_URL=")
	if err != nil || !strings.HasPrefix(s.url, "http://127.0.0.1:") {
		t.Fatalf("the stand-in printed %q: %v", line, err)
	}
	go io.Copy(io.Discard, stdout)
	return s
}

func (s *standin) env() []string {
	return []string{"ARV_ANTHROPIC_URL=" + s.url, "ANTHROPIC_API_KEY=" + e2eKey}
}

// lines are the requests the stand-in has logged: "request N sha256=H rule".
func (s *standin) lines(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(s.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// hash is request n's body hash (1-based).
func (s *standin) hash(t *testing.T, n int) string {
	t.Helper()
	l := s.lines(t)
	if len(l) < n {
		t.Fatalf("the stand-in logged %d requests, want at least %d", len(l), n)
	}
	return strings.Fields(l[n-1])[2]
}

// waitFor waits until the stand-in has logged n requests.
func (s *standin) waitFor(t *testing.T, n int) {
	t.Helper()
	for deadline := time.Now().Add(4 * gateTimeout); len(s.lines(t)) < n; {
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in got %d requests, want %d", len(s.lines(t)), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// resumeStage copies examples/resume's script and sources into a temp
// dir laid out like the repo, where every run of a test happens.
func resumeStage(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"research.arv", "sources/index.txt", "sources/api-gateway.md", "sources/orders-db.md", "sources/cdn-edge.md"} {
		b, err := os.ReadFile(filepath.Join("..", "examples", "resume", f))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, "examples", "resume", f)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, dst, string(b))
	}
	return dir
}

func resumeRules(t *testing.T) string {
	abs, err := filepath.Abs(filepath.Join("..", "examples", "resume", "model.json"))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// The demo, checked: killed with model call 4 in flight, the resume sends
// only that call again, byte for byte, and the one after it. Both are
// byte for byte what an uninterrupted run sends. No tool runs twice: a
// note edited after the kill does not change what the model is sent. The
// finished log replays offline, twice, with the same output.
func TestExamplesResumeKillNine(t *testing.T) {
	t.Parallel()
	stage := resumeStage(t)
	refAPI := startStandin(t, resumeRules(t), 0)
	ref := run(t, spec{dir: stage, env: refAPI.env(), timeout: 90 * time.Second,
		args: append(append([]string{"run", "--record", filepath.Join(t.TempDir(), "ref.jsonl")}, resumeGrants...), resumeScript)})
	if ref.code != 0 || ref.stderr != "" || !strings.HasPrefix(ref.stdout, "The longest outage was orders-db") || len(refAPI.lines(t)) != 5 {
		t.Fatalf("the uninterrupted run sent %d requests\n%s", len(refAPI.lines(t)), ref)
	}

	api := startStandin(t, resumeRules(t), 4)
	log := filepath.Join(t.TempDir(), "run.jsonl")
	cmd, out := startArv(t, stage, api.env(), append(append([]string{"run", "--record", log, "--fsync"}, resumeGrants...), resumeScript)...)
	api.waitFor(t, 4)
	cmd.Process.Kill()
	cmd.Wait()
	lines := readLogLines(t, log)
	if out.String() != "" || kinds(lines, "llm") != 3 || kinds(lines, "llm_reserve") != 4 || kinds(lines, "read_file") != 3 ||
		lines[len(lines)-1].End != nil {
		t.Fatalf("killed: printed %q; log: %d llm, %d llm_reserve, %d read_file", out, kinds(lines, "llm"),
			kinds(lines, "llm_reserve"), kinds(lines, "read_file"))
	}
	// The log holds this note's text. A resume that read it again would
	// send the model other bytes.
	note := filepath.Join(stage, "examples", "resume", "sources", "api-gateway.md")
	mustWrite(t, note, "edited after the kill\n")

	res := run(t, spec{dir: stage, env: api.env(), timeout: 90 * time.Second,
		args: append(append([]string{"run", "--resume", log}, resumeGrants...), resumeScript)})
	if res.code != 0 || res.stderr != "" || res.stdout != ref.stdout {
		t.Fatalf("resume\n%s", res)
	}
	got := api.lines(t)
	if len(got) != 6 || !strings.HasSuffix(got[3], " held") || api.hash(t, 5) != api.hash(t, 4) ||
		api.hash(t, 4) != refAPI.hash(t, 4) || api.hash(t, 6) != refAPI.hash(t, 5) {
		t.Fatalf("requests:\n%s\nthe uninterrupted run's:\n%s", strings.Join(got, "\n"), strings.Join(refAPI.lines(t), "\n"))
	}
	for i := 1; i <= 3; i++ {
		if api.hash(t, i) != refAPI.hash(t, i) {
			t.Fatalf("request %d differs from the uninterrupted run's", i)
		}
	}
	lines = readLogLines(t, log)
	if kinds(lines, "llm") != 5 || kinds(lines, "llm_reserve") != 5 || kinds(lines, "read_file") != 4 || lines[len(lines)-1].End == nil {
		t.Fatalf("finished log: %d llm, %d llm_reserve, %d read_file", kinds(lines, "llm"), kinds(lines, "llm_reserve"), kinds(lines, "read_file"))
	}
	read := map[string]bool{}
	for _, l := range lines {
		if l.Kind == "read_file" {
			if read[string(l.Req)] {
				t.Fatalf("read twice: %s", l.Req)
			}
			read[string(l.Req)] = true
		}
	}
	noKeyIn(t, log)

	for i := 0; i < 2; i++ {
		rep := run(t, spec{dir: stage, args: []string{"run", "--replay", log, resumeScript}})
		if rep.code != 0 || rep.stdout != ref.stdout || len(api.lines(t)) != 6 {
			t.Fatalf("replay %d: %d requests\n%s", i+1, len(api.lines(t)), rep)
		}
	}
}
