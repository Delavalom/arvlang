package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const p10SecretTwo = `let s = secret_env("ARV_TOKEN");
let get = fn(p) { http({"url": "{{URL}}" + p, "headers": {"Authorization": "Bearer " + s}})["body"] };
puts(get("/one"));
puts(get("/hold"));
puts("done");`

// SIGKILL while the second request is held, then --resume: secret_env and
// the first request replay from the log, and the resumed run reads the
// variable again, so the second request goes out with the token. The log
// never holds it.
func TestP10SecretResume(t *testing.T) {
	t.Parallel()
	s := newSecretServer(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "main.arv")
	mustWrite(t, script, strings.ReplaceAll(p10SecretTwo, "{{URL}}", s.URL))
	log := filepath.Join(dir, "run.jsonl")
	allow := []string{"--allow", "env=ARV_TOKEN", "--allow", "net=127.0.0.1"}
	cmd := exec.Command(arvBin, append(append([]string{"run", "--record", log, "--fsync"}, allow...), script)...)
	cmd.Env, cmd.Dir = tokenEnv, dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(gateTimeout)
	for len(s.got()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cmd.Process.Kill()
	cmd.Wait()
	if out.String() != "ok /one\n" {
		t.Fatalf("before the kill: %q, %q", out.String(), s.got())
	}
	s.release()
	crashed, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "second.jsonl") // a resume appends to its log
	if err := os.WriteFile(other, crashed, 0o600); err != nil {
		t.Fatal(err)
	}

	// The variable changed: the held request needs the text, which this
	// run cannot vouch for. It fails with kind replay and sends nothing.
	changed := secretRun(t, dir, s.URL, p10SecretTwo, []string{p10Var + "=changed-value-7d1"}, append([]string{"--resume", other}, allow...)...)
	if changed.code != 1 || !strings.Contains(changed.stderr, "knows only the hash") || strings.Contains(changed.stderr, "changed-value-7d1") {
		t.Fatalf("resume with a changed variable\n%s", changed)
	}
	if len(s.got()) != 2 {
		t.Fatalf("a request was sent: %q", s.got())
	}
	res := secretRun(t, dir, s.URL, p10SecretTwo, tokenEnv, append([]string{"--resume", log}, allow...)...)
	if res.code != 0 || res.stdout != "ok /one\nok /hold\ndone\n" || res.stderr != "" {
		t.Fatalf("resume\n%s", res)
	}
	want := []string{"/one Bearer " + p10Canary, "/hold Bearer " + p10Canary, "/hold Bearer " + p10Canary}
	if got := s.got(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("the server got %q", got)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	noCanaryIn(t, "the resumed log", string(b))
	rep := secretRun(t, dir, s.URL, p10SecretTwo, nil, "--replay", log)
	if rep.code != 0 || rep.stdout != res.stdout || len(s.got()) != 3 {
		t.Fatalf("replay of the resumed log\n%s", rep)
	}
}

// Models never see the secret: a prompt holding it is refused before the
// call; a tool returning it gives the model an error result naming no
// value. No request body holds the token (nor the API key).
func TestP10SecretNeverReachesAModel(t *testing.T) {
	t.Parallel()
	api := newLLMAPI(t, nil,
		okTools(40, 9, use("t1", "leak", `{}`)),
		okText("done", 50, 5),
	)
	src := `let s = secret_env("ARV_TOKEN");
let tools = {"leak": fn() { {"token": "Bearer " + s} }};
puts(match ask(` + haiku + `, "q " + s) { ok(v) => v, err(e) => e["message"] });
puts(agent(` + sonnet + `, "go", tools));`
	env := append([]string{"ARV_ANTHROPIC_URL=" + api.URL + "/v1/messages", "ANTHROPIC_API_KEY=" + e2eKey}, tokenEnv...)
	res := secretRun(t, t.TempDir(), "", src, env,
		"--allow", "env=ARV_TOKEN", "--allow", allowLLM, "--allow", "tool=leak")
	if res.code != 0 || res.stdout != "ask: a secret is never sent to a model\ndone\n" || strings.Contains(res.stderr, e2eKey) {
		t.Fatalf("%s", res)
	}
	bodies := api.requests()
	if len(bodies) != 2 {
		t.Fatalf("%d model requests, want 2 (the agent's two turns)", len(bodies))
	}
	for _, b := range bodies {
		noCanaryIn(t, "a model request", b)
	}
	if !strings.Contains(bodies[1], "secret refused: a tool result cannot hold a secret") {
		t.Fatalf("the tool result is not the refusal:\n%s", bodies[1])
	}
}
