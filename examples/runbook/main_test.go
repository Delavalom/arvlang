package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/delavalom/arvlang/arv"
	"github.com/delavalom/arvlang/arv/runtime"
)

const (
	planStaging = "plan staging: web.yaml@v1 -> web.yaml@v2\n"
	planProd    = "plan prod: web.yaml@v1 -> web.yaml@v2\n"
	bothApplied = "cluster: prod=[web.yaml@v1 web.yaml@v2] staging=[web.yaml@v1 web.yaml@v2]\n"
)

// runIn runs cfg with stdin and returns the exit code, stdout and stderr.
func runIn(cfg config, stdin string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(cfg, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Two yeses: plan, approve and apply staging, then prod.
func TestRunbookApprovedRollout(t *testing.T) {
	code, out, errOut := runIn(config{answers: "answers-yes.txt"}, "")
	want := planStaging + "applied staging: web.yaml@v2\n" + planProd + "applied prod: web.yaml@v2\n" + bothApplied
	if code != 0 || out != want {
		t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errOut)
	}
	if n := strings.Count(errOut, "approve? [ops]"); n != 2 {
		t.Fatalf("asked %d times, want 2:\n%s", n, errOut)
	}
}

// A no for prod stops the rollout there, with a message, and prod keeps
// what it had.
func TestRunbookNoStopsProd(t *testing.T) {
	code, out, errOut := runIn(config{answers: "answers-no-prod.txt"}, "")
	want := planStaging + "applied staging: web.yaml@v2\n" + planProd +
		"stopped: ops said no to prod, so nothing was applied there\n" +
		"cluster: prod=[web.yaml@v1] staging=[web.yaml@v1 web.yaml@v2]\n"
	if code != 0 || out != want {
		t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %s", code, out, want, errOut)
	}
}

// On the terminal, only y or yes approves; a closed terminal is a no.
func TestRunbookTerminal(t *testing.T) {
	for _, c := range []struct{ stdin, cluster string }{
		{"y\nyes\n", "prod=[web.yaml@v1 web.yaml@v2] staging=[web.yaml@v1 web.yaml@v2]"},
		{"yes\nok\n", "prod=[web.yaml@v1] staging=[web.yaml@v1 web.yaml@v2]"},
		{"", "prod=[web.yaml@v1] staging=[web.yaml@v1]"},
	} {
		code, out, errOut := runIn(config{}, c.stdin)
		if code != 0 || !strings.HasSuffix(out, "cluster: "+c.cluster+"\n") {
			t.Fatalf("stdin %q: exit %d\n%s%s", c.stdin, code, out, errOut)
		}
	}
}

// approve needs approver(role), and the host grants approver("ops")
// alone: a script that asks another role is denied before anyone is
// asked (I1), and so is one with no approver grant at all.
func TestRunbookApproverIsAGrant(t *testing.T) {
	var prompts bytes.Buffer
	c, _ := loadCluster("")
	h := &host{c: c, ans: &answers{lines: []string{"y", "y"}}, prompt: &prompts}
	src := `match approve("security", "rotate keys") { ok(v) => puts("asked"), err(e) => puts(e.kind) }`
	for _, caps := range [][]runtime.Capability{grants, nil} {
		var out bytes.Buffer
		if _, err := arv.Run(src, arv.Options{Caps: caps, Effects: h.effects(), Out: &out}); err != nil || out.String() != "capability\n" {
			t.Fatalf("caps %v: %v, printed %q", caps, err, out.String())
		}
	}
	if prompts.Len() != 0 {
		t.Fatalf("someone was asked: %q", prompts.String())
	}
}

// A replay answers every approval from the log: it asks nobody, applies
// nothing, and prints the same lines (I7).
func TestRunbookReplayAsksNobody(t *testing.T) {
	log := filepath.Join(t.TempDir(), "run.jsonl")
	code, out, errOut := runIn(config{answers: "answers-no-prod.txt", record: log}, "")
	if code != 0 {
		t.Fatalf("record: exit %d: %s", code, errOut)
	}
	lines, _, _ := strings.Cut(out, "cluster: ")
	code, rout, rerr := runIn(config{replay: log}, "y\ny\n")
	if code != 0 || rout != lines+"cluster: prod=[web.yaml@v1] staging=[web.yaml@v1]\n" || rerr != "" {
		t.Fatalf("replay: exit %d\nstdout %q\nstderr %q", code, rout, rerr)
	}
}

// The log answers "who approved what, when": -audit prints each
// approval with the role asked, the summary, the answer and its time,
// and each apply.
func TestRunbookAudit(t *testing.T) {
	log := filepath.Join(t.TempDir(), "run.jsonl")
	if code, _, errOut := runIn(config{answers: "answers-no-prod.txt", record: log}, ""); code != 0 {
		t.Fatalf("record: %s", errOut)
	}
	code, out, errOut := runIn(config{audit: log}, "")
	if code != 0 {
		t.Fatalf("audit: %s", errOut)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	wants := []string{
		`run started `,
		`root asked ops to approve "apply web.yaml@v2 to staging (web.yaml@v1 -> web.yaml@v2)": yes`,
		`root k8s_apply staging web.yaml@v2: applied`,
		`root asked ops to approve "apply web.yaml@v2 to prod (web.yaml@v1 -> web.yaml@v2)": no`,
	}
	if len(lines) != len(wants) {
		t.Fatalf("audit:\n%s", out)
	}
	for i, w := range wants {
		if !strings.Contains(lines[i], w) {
			t.Fatalf("audit line %d %q lacks %q", i, lines[i], w)
		}
	}
	if !strings.HasSuffix(lines[0], `with k8s("staging"), k8s("prod"), approver("ops")`) {
		t.Fatalf("audit header %q", lines[0])
	}
}

func TestRunbookFlags(t *testing.T) {
	if code, _, errOut := runIn(config{record: "a", replay: "b"}, ""); code != 1 || !strings.Contains(errOut, "exclude each other") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if code, _, errOut := runIn(config{answers: "no-such-file"}, ""); code != 1 || !strings.Contains(errOut, "no-such-file") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}
