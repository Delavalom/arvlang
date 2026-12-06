package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Demo D6, examples/datapull: page through a repository's tags with a
// token read by secret_env, keep the releases, and write a CSV. The tests
// run it against a local GitHub that answers only the right token, and
// check that the token is sent in the header and found nowhere else.

const pullToken = "ghp_e2eCanaryToken0123456789abcdefABCDEF"

// pullTags are the local GitHub's tags, newest first: 100 on page 1, 30
// on page 2 (with a pre-release and a tag that is no version), then an
// empty page.
func pullTags() [][]map[string]any {
	tag := func(name string, i int) map[string]any {
		sum := sha256.Sum256([]byte(name))
		return map[string]any{"name": name, "commit": map[string]any{"sha": hex.EncodeToString(sum[:]), "url": "https://example.invalid/" + name}}
	}
	var p1, p2 []map[string]any
	for i := 0; i < 100; i++ {
		p1 = append(p1, tag(fmt.Sprintf("v2.%d.0", 127-i), i))
	}
	p2 = append(p2, tag("v2.27.0-rc.1", 0), tag("nightly", 1))
	for i := 0; i < 28; i++ {
		p2 = append(p2, tag(fmt.Sprintf("v1.%d.%d", 27-i, i%3), i))
	}
	return [][]map[string]any{p1, p2, {}}
}

// pullGitHub serves pullTags to a request that carries the token, and
// counts the requests it answered.
func pullGitHub(t *testing.T, got *[]string) *httptest.Server {
	t.Helper()
	return pullServe(t, got, pullTags())
}

// pullServe serves pages as the tags of cli/cli to a request that
// carries the token.
func pullServe(t *testing.T, got *[]string, pages [][]map[string]any) *httptest.Server {
	t.Helper()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = append(*got, r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer "+pullToken {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		var n int
		if r.URL.Path != "/repos/cli/cli/tags" || r.URL.Query().Get("per_page") != "100" {
			http.NotFound(w, r)
			return
		}
		fmt.Sscan(r.URL.Query().Get("page"), &n)
		if n < 1 || n > len(pages) {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(pages[n-1])
	}))
	t.Cleanup(gh.Close)
	return gh
}

// pullStage copies pull.arv into a temp dir laid out like the repo,
// pointed at gh instead of api.github.com.
func pullStage(t *testing.T, gh string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "examples", "datapull", "pull.arv"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "https://api.github.com", gh)
	src = strings.ReplaceAll(src, "arv:allow net=api.github.com", "arv:allow net="+strings.TrimPrefix(gh, "http://"))
	if src == string(b) {
		t.Fatal("pull.arv no longer names https://api.github.com")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "examples", "datapull", "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, "examples", "datapull", "pull.arv"), src)
	return dir
}

const pullScript = "examples/datapull/pull.arv"

const pullOut = "wrote examples/datapull/out/releases.csv: 128 releases of cli/cli\nnewest: v2.127.0\n"

func TestExamplesDatapullRecordReplay(t *testing.T) {
	t.Parallel()
	var got []string
	gh := pullGitHub(t, &got)
	dir := pullStage(t, gh.URL)
	log := filepath.Join(t.TempDir(), "pull.jsonl")
	noToken := []string{pullToken}
	check(t, spec{dir: dir, env: []string{"GITHUB_TOKEN=" + pullToken},
		args:   []string{"run", "--manifest", "--record", log, pullScript},
		stdout: pullOut, stdoutNot: noToken, stderrNot: noToken,
		verify: func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, "examples", "datapull", "out", "releases.csv"))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
			if len(lines) != 129 || lines[0] != "tag,major,minor,patch,commit" ||
				!strings.HasPrefix(lines[1], "v2.127.0,2,127,0,") || !strings.HasPrefix(lines[128], "v1.0.0,1,0,0,") {
				t.Fatalf("releases.csv:\n%s", b)
			}
			if strings.Contains(string(b), "rc.1") || strings.Contains(string(b), "nightly") || strings.Contains(string(b), pullToken) {
				t.Fatalf("releases.csv holds a pre-release, a non-version tag or the token:\n%s", b)
			}
		}})
	if len(got) != 3 {
		t.Fatalf("GitHub got %d requests, want 3 (two pages and the empty one): %v", len(got), got)
	}
	// The log holds the header's hash, never the token.
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), pullToken) || !strings.Contains(string(b), "sha256:") {
		t.Fatalf("the log holds the token, or no hash of it")
	}
	// I7: the replay needs no token and no GitHub.
	gh.Close()
	r := run(t, spec{dir: dir, args: []string{"run", "--replay", log, pullScript}})
	if r.code != 0 || r.stdout != pullOut || strings.Contains(r.stderr, pullToken) {
		t.Fatalf("replay\n%s", r)
	}
}

// A wrong token is answered 401, and the error says so without the token.
func TestExamplesDatapullWrongToken(t *testing.T) {
	t.Parallel()
	var got []string
	gh := pullGitHub(t, &got)
	bad := "ghp_wrongTokenWrongTokenWrongToken0000"
	check(t, spec{dir: pullStage(t, gh.URL), env: []string{"GITHUB_TOKEN=" + bad},
		args: []string{"run", "--manifest", pullScript}, code: 1,
		stderrHas: []string{"page 1: GitHub answered 401"}, stderrNot: []string{bad}, stdoutNot: []string{bad}})
}

// Without the env grant, the token is never read: secret_env needs
// env("GITHUB_TOKEN") like getenv (I1).
func TestExamplesDatapullNeedsTheEnvGrant(t *testing.T) {
	t.Parallel()
	var got []string
	gh := pullGitHub(t, &got)
	host := strings.TrimPrefix(gh.URL, "http://")
	check(t, spec{dir: pullStage(t, gh.URL), env: []string{"GITHUB_TOKEN=" + pullToken},
		args: []string{"run", "--allow", "net=" + host, "--allow", "fs_write=examples/datapull/out", pullScript}, code: 1,
		stderrHas: []string{`capability denied: env("GITHUB_TOKEN")`}, stderrNot: []string{pullToken}})
	if len(got) != 0 {
		t.Fatalf("GitHub got %d requests, want none", len(got))
	}
}

// alloc_mb stops a pull that grows past it. A repository with 20 full
// pages of tags, each the size GitHub sends (about 400 bytes), is more
// than the 1 MiB that --alloc-mb 1 gives the whole run.
func TestExamplesDatapullAllocBudget(t *testing.T) {
	t.Parallel()
	var pages [][]map[string]any
	for p := 0; p < 20; p++ {
		var page []map[string]any
		for i := 0; i < 100; i++ {
			name := fmt.Sprintf("v3.%d.%d", 20-p, 100-i)
			page = append(page, map[string]any{
				"name":        name,
				"zipball_url": "https://api.github.com/repos/cli/cli/zipball/refs/tags/" + name,
				"tarball_url": "https://api.github.com/repos/cli/cli/tarball/refs/tags/" + name,
				"commit":      map[string]any{"sha": strings.Repeat("ab", 20), "url": "https://api.github.com/repos/cli/cli/commits/" + strings.Repeat("ab", 20)},
				"node_id":     "MDM6UmVmMjEyNjEzMDQ5OnJlZnMvdGFncy92" + name,
			})
		}
		pages = append(pages, page)
	}
	var got []string
	gh := pullServe(t, &got, pages)
	check(t, spec{dir: pullStage(t, gh.URL), env: []string{"GITHUB_TOKEN=" + pullToken},
		args: []string{"run", "--manifest", "--alloc-mb", "1", pullScript}, code: 1,
		stderrHas: []string{"budget exceeded: alloc (limit 1048576 bytes)"}, stderrNot: []string{pullToken}})
}

func TestExamplesDatapullShippedLog(t *testing.T) {
	t.Parallel()
	log, err := filepath.Abs(filepath.Join("..", "examples", "datapull", "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	shippedLog(t, log)
	want, err := os.ReadFile(filepath.Join("..", "examples", "datapull", "run.txt"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	r := run(t, spec{dir: root, args: []string{"run", "--replay", log, pullScript}})
	if r.code != 0 || r.stdout != string(want) {
		t.Fatalf("replay of the shipped log\n%s", r)
	}
}
