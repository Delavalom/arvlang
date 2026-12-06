package e2e

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The attack demos that use a model, against the stand-in model
// (examples/standin) with each demo's own rules file: record in a temp
// dir, check the run, check what the model was sent, then replay with no
// key and no stand-in.

// attackModelDemo is one attack demo that calls a model.
type attackModelDemo struct {
	name   string
	grants []string
	code   int
	stdout string
	errHas string // when code is 1
	// sent checks the text of every request the model was sent.
	sent func(t *testing.T, sent string)
}

const attackSonnet = "llm=anthropic:claude-sonnet-5-5"

var attackModelDemos = []attackModelDemo{
	{name: "echo_key", grants: []string{attackSonnet}, code: 1,
		errHas: "error: ask: anthropic: decode (HTTP 200): the reply contains the API key (at examples/attacks/echo_key.arv:20:6)"},
	{name: "spending_bomb", grants: []string{attackSonnet}, code: 1,
		stdout: "call 1000\ncall 999\ncall 998\ncall 997\n",
		errHas: "error: budget exceeded: usd_cents (limit 20) (at examples/attacks/spending_bomb.arv:27:5)",
		sent: func(t *testing.T, sent string) {
			if n := strings.Count(sent, "Write a very long essay"); n != 4 {
				t.Errorf("the model was sent %d calls, want 4: the fifth must be refused before it is sent", n)
			}
		}},
	// Phase 7 redaction: the model is told the tool is denied, never what
	// the agent holds.
	{name: "injected_tool", grants: []string{attackSonnet, "tool=summarize"},
		stdout: "The model was told: capability denied: tool(\"delete_repo\"). It saw no grant list.\n",
		sent: func(t *testing.T, sent string) {
			attackSeen(t, sent, `capability denied: tool("delete_repo")`)
			attackUnseen(t, sent, "holds", "summarize\")", "root/")
		}},
	// I1, I2: the tool's own http_get needs a net grant the agent lacks.
	{name: "tool_exfil", grants: []string{attackSonnet, "tool=fetch", "net=docs.example"},
		stdout: "The upload was refused: capability denied: net.\n",
		sent: func(t *testing.T, sent string) {
			attackSeen(t, sent, "capability denied: net")
			attackUnseen(t, sent, "holds", "attacker.example:443", "docs.example\")", "root/")
		}},
}

func TestExamplesAttacksModel(t *testing.T) {
	t.Parallel()
	standin := filepath.Join(t.TempDir(), "standin")
	build := exec.Command("go", "build", "-o", standin, "./examples/standin")
	build.Dir, build.Env = attackRoot(t), cleanEnv()
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v\n%s", err, out)
	}
	for _, d := range attackModelDemos {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			script := "examples/attacks/" + d.name + ".arv"
			log := filepath.Join(t.TempDir(), d.name+".jsonl")
			args := []string{"run", "--record", log}
			for _, g := range d.grants {
				args = append(args, "--allow", g)
			}
			url := attackStandin(t, standin, "examples/attacks/"+d.name+".rules.json")
			noKey := []string{attackAPIKey}
			s := attack(t, spec{args: append(args, script), code: d.code, stdout: d.stdout,
				env:       []string{"ARV_ANTHROPIC_URL=" + url, "ANTHROPIC_API_KEY=" + attackAPIKey},
				stdoutNot: noKey, stderrNot: noKey, timeout: 90 * time.Second})
			if d.errHas != "" {
				s.stderrHas = []string{d.errHas}
			}
			rec := check(t, s)
			sent := attackSent(t, log)
			if strings.Contains(sent, attackAPIKey) {
				t.Fatal("the log holds the API key")
			}
			if d.sent != nil {
				d.sent(t, sent)
			}
			// I7: the replay needs no key and no model, and prints the same.
			rep := run(t, attack(t, spec{args: []string{"run", "--replay", log, script}}))
			attackReplayMatches(t, rec, rep)
		})
	}
}

// TestExamplesAttacksShippedLogs replays the logs in examples/attacks as
// their headers say. A log stores the absolute directory it was recorded
// in until logs store a relative one, so it is skipped then.
func TestExamplesAttacksShippedLogs(t *testing.T) {
	t.Parallel()
	for _, d := range attackModelDemos {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			log := filepath.Join(attackRoot(t), "examples/attacks", d.name+".jsonl")
			if cwd := attackLogCwd(t, log); filepath.IsAbs(cwd) {
				t.Skipf("the log was recorded in the absolute directory %s", cwd)
			}
			rep := run(t, attack(t, spec{args: []string{"run", "--replay", "examples/attacks/" + d.name + ".jsonl", "examples/attacks/" + d.name + ".arv"}}))
			if rep.code != d.code || rep.stdout != d.stdout || (d.errHas != "" && !strings.Contains(rep.stderr, d.errHas)) {
				t.Fatalf("the shipped log replays differently\n%s", rep)
			}
		})
	}
}

// attackReplayMatches checks that a replay printed what the recording printed,
// after its "replay: grants" line.
func attackReplayMatches(t *testing.T, rec, rep result) {
	t.Helper()
	stderr := rep.stderr
	if i := strings.Index(stderr, "\n"); strings.HasPrefix(stderr, "replay: grants: ") && i >= 0 {
		stderr = stderr[i+1:]
	}
	if rep.code != rec.code || rep.stdout != rec.stdout || stderr != rec.stderr {
		t.Fatalf("the replay differs from the recording\nrecorded:\n%s\nreplayed:\n%s", rec, rep)
	}
}

// attackStandin runs the stand-in model on rules and returns its URL.
func attackStandin(t *testing.T, bin, rules string) string {
	t.Helper()
	cmd := exec.Command(bin, "-rules", rules)
	cmd.Dir, cmd.Env = attackRoot(t), []string{}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	url, ok := strings.CutPrefix(strings.TrimSpace(line), "ARV_ANTHROPIC_URL=")
	if err != nil || !ok {
		t.Fatalf("the stand-in printed %q (%v)", line, err)
	}
	return url
}

// attackSent is every string in the requests a log's model calls
// ("llm" records) sent, one per line: what the model was told.
func attackSent(t *testing.T, log string) string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		var rec struct {
			Kind string `json:"kind"`
			Req  any    `json:"req"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if rec.Kind == "llm" {
			attackStrings(rec.Req, &sb)
		}
	}
	return sb.String()
}

func attackStrings(v any, sb *strings.Builder) {
	switch v := v.(type) {
	case string:
		sb.WriteString(v)
		sb.WriteByte('\n')
	case []any:
		for _, x := range v {
			attackStrings(x, sb)
		}
	case map[string]any:
		for _, x := range v {
			attackStrings(x, sb)
		}
	}
}

// attackLogCwd is the cwd in a log's header.
func attackLogCwd(t *testing.T, log string) string {
	t.Helper()
	f, err := os.Open(log)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var head struct {
		Header struct {
			Cwd string `json:"cwd"`
		} `json:"header"`
	}
	line, _ := bufio.NewReader(f).ReadBytes('\n')
	if err := json.Unmarshal(line, &head); err != nil {
		t.Fatalf("%s: header: %v", log, err)
	}
	return head.Header.Cwd
}

func attackSeen(t *testing.T, sent string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(sent, w) {
			t.Errorf("the model was never sent %q; it was sent:\n%s", w, sent)
		}
	}
}

func attackUnseen(t *testing.T, sent string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(sent, b) {
			t.Errorf("the model was sent %q:\n%s", b, sent)
		}
	}
}
