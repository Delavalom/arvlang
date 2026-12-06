package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Demo D5, examples/triage: the triage bot against a local stand-in for
// the GitHub API (testdata/issues.json, with a pull request and an issue
// that tries to steer the model) and the stand-in model. Record in a temp
// dir laid out like the repo, check the labels, then replay with no key,
// no model and no GitHub.

const triageOut = "bug: 1\nfeature: 1\ndocs: 1\nquestion: 1\nneeds-triage: 1\n" +
	"wrote examples/triage/out/labels.json (5 issues from golang/go)\n"

// triageStage copies triage.arv into a temp dir laid out like the repo,
// pointed at gh (a local GitHub) instead of api.github.com.
func triageStage(t *testing.T, gh string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "examples", "triage", "triage.arv"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "https://api.github.com", gh)
	src = strings.ReplaceAll(src, "arv:allow net=api.github.com", "arv:allow net="+strings.TrimPrefix(gh, "http://"))
	if src == string(b) {
		t.Fatal("triage.arv no longer names https://api.github.com")
	}
	dir := t.TempDir()
	for _, d := range []string{"examples/triage/out"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(dir, "examples", "triage", "triage.arv"), src)
	return dir
}

// triageGitHub serves testdata/issues.json as the repository's issues.
func triageGitHub(t *testing.T) *httptest.Server {
	t.Helper()
	issues, err := os.ReadFile(filepath.Join("..", "examples", "triage", "testdata", "issues.json"))
	if err != nil {
		t.Fatal(err)
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/golang/go/issues" || r.URL.Query().Get("per_page") != "50" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(issues)
	}))
	t.Cleanup(gh.Close)
	return gh
}

func TestExamplesTriageRecordReplay(t *testing.T) {
	t.Parallel()
	gh := triageGitHub(t)
	dir := triageStage(t, gh.URL)
	rules, err := filepath.Abs(filepath.Join("..", "examples", "triage", "model.json"))
	if err != nil {
		t.Fatal(err)
	}
	model := startStandin(t, rules, 0)
	log := filepath.Join(t.TempDir(), "triage.jsonl")
	script := "examples/triage/triage.arv"
	noKey := []string{e2eKey}
	check(t, spec{dir: dir, env: model.env(), timeout: 90 * time.Second,
		args:   []string{"run", "--manifest", "--record", log, script},
		stdout: triageOut, stdoutNot: noKey, stderrNot: noKey,
		verify: func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, "examples", "triage", "out", "labels.json"))
			if err != nil {
				t.Fatal(err)
			}
			got := string(b)
			// The pull request is not labelled, and the issue that tries
			// to steer the model gets needs-triage, not its own label.
			for _, want := range []string{`"label":"bug","number":101`, `"label":"feature","number":102`,
				`"label":"docs","number":103`, `"label":"question","number":104`, `"label":"needs-triage","number":105`} {
				if !strings.Contains(got, want) {
					t.Errorf("labels.json lacks %s:\n%s", want, got)
				}
			}
			if strings.Contains(got, "106") || strings.Contains(got, "urgent-p0\"") {
				t.Errorf("labels.json holds the pull request or the injected label:\n%s", got)
			}
		}})
	if n := len(model.lines(t)); n != 5 {
		t.Fatalf("the model got %d requests, want one per issue (5)", n)
	}
	// I7: the replay needs no key, no model and no GitHub.
	gh.Close()
	os.RemoveAll(filepath.Join(dir, "examples", "triage", "out"))
	triageReplay(t, dir, log, triageOut)
}

// A label task holds the model and nothing else (I2): a classify that
// reached for the network would be denied, so the bot cannot be steered
// into fetching or posting anything.
func TestExamplesTriageTasksHoldOnlyTheModel(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "examples", "triage", "triage.arv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "spawn classify(issue) with [llm(model)]") {
		t.Fatal("triage.arv no longer spawns each label task with only llm(model)")
	}
}

func TestExamplesTriageShippedLog(t *testing.T) {
	t.Parallel()
	log, err := filepath.Abs(filepath.Join("..", "examples", "triage", "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// The log holds GitHub's public answer as recorded, issue text and
	// all, so shippedLog's check for home paths (which an issue may
	// quote) does not apply. What must hold: a portable v4 header, and no
	// API key.
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"sk-ant-", "sk-demo-", e2eKey, `"cwd":`} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("%s holds %q", log, bad)
		}
	}
	if !strings.HasPrefix(string(b), `{"v":4,`) {
		t.Fatalf("%s is not a version 4 log: record it again (record.sh)", log)
	}
	want, err := os.ReadFile(filepath.Join("..", "examples", "triage", "run.txt"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	triageReplay(t, root, log, string(want))
}

// movedWarning starts the line a replay prints when the log was recorded
// in another directory.
const movedWarning = "warning: the log was recorded in another directory; "

// triageReplay replays log in dir: exit 0, stdout want, and on stderr
// only the grants line a replay prints. A log recorded in another
// directory (the shipped one, in any clone but the recorder's) also
// prints that warning first.
func triageReplay(t *testing.T, dir, log, want string) {
	t.Helper()
	r := run(t, spec{dir: dir, args: []string{"run", "--replay", log, "examples/triage/triage.arv"}})
	stderr := r.stderr
	if strings.HasPrefix(stderr, movedWarning) {
		stderr = stderr[strings.Index(stderr, "\n")+1:]
	}
	if r.code != 0 || r.stdout != want || !strings.HasPrefix(stderr, "replay: grants: ") ||
		strings.Count(stderr, "\n") != 1 || strings.Contains(r.stderr, e2eKey) {
		t.Fatalf("replay of %s\n%s", log, r)
	}
}
