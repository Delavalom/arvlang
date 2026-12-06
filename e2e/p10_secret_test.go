package e2e

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Phase 10 secrets through the binary. The canary is the token a program
// reads with secret_env; it must reach the test server in a header and
// nowhere else: not stdout, stderr, the log file or a model request.
const (
	p10Canary = "tok-CANARY-e2e-p10-0c3f1d"
	p10Var    = "ARV_TOKEN"
)

// secretServer records the Authorization header each path received and
// answers "ok <path>", never the header.
//
//	/hold     waits until release is called (resume tests)
//	/r307     307 to http://localhost:PORT/seen
//	/r308     308 to http://localhost:PORT/seen
type secretServer struct {
	*httptest.Server
	port    string
	mu      sync.Mutex
	seen    []string // "path Authorization"
	hold    chan struct{}
	release func()
}

func newSecretServer(t *testing.T) *secretServer {
	t.Helper()
	s := &secretServer{hold: make(chan struct{})}
	var once sync.Once
	s.release = func() { once.Do(func() { close(s.hold) }) }
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen = append(s.seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		s.mu.Unlock()
		switch r.URL.Path {
		case "/hold":
			select {
			case <-s.hold:
			case <-r.Context().Done():
				return
			}
		case "/r307", "/r308":
			code, _ := strconv.Atoi(r.URL.Path[2:])
			http.Redirect(w, r, "http://localhost:"+s.port+"/seen", code)
			return
		}
		fmt.Fprintf(w, "ok %s", r.URL.Path)
	}))
	s.port = strconv.Itoa(s.Listener.Addr().(*net.TCPAddr).Port)
	t.Cleanup(s.release)
	t.Cleanup(s.Close)
	return s
}

func (s *secretServer) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

// secretRun writes src ({{URL}} the server's) to dir/main.arv and runs the
// binary there with args before the script and env as its environment.
func secretRun(t *testing.T, dir, url, src string, env []string, args ...string) result {
	t.Helper()
	script := filepath.Join(dir, "main.arv")
	mustWrite(t, script, strings.ReplaceAll(src, "{{URL}}", url))
	res := run(t, spec{args: append(append([]string{"run"}, args...), script), env: env, dir: dir})
	noCanaryIn(t, "the output", res.stdout+res.stderr)
	for _, c := range goCrash {
		if strings.Contains(res.stderr, c) {
			t.Fatalf("the binary crashed\n%s", res)
		}
	}
	return res
}

func noCanaryIn(t *testing.T, where, text string) {
	t.Helper()
	if strings.Contains(text, p10Canary) {
		t.Fatalf("%s holds the secret:\n%s", where, text)
	}
}

var tokenEnv = []string{p10Var + "=" + p10Canary}

const p10SecretGet = `let s = secret_env("ARV_TOKEN");
let r = http({"url": "{{URL}}/api", "headers": {"Authorization": "Bearer " + s}});
puts(r["status"]);
puts(r["body"]);`

// The token goes out in the header; the log holds only hashes; a replay
// with the variable unset prints the same and sends nothing.
func TestP10SecretHeaderNotLogged(t *testing.T) {
	t.Parallel()
	s := newSecretServer(t)
	dir := t.TempDir()
	log := filepath.Join(dir, "run.jsonl")
	rec := secretRun(t, dir, s.URL, p10SecretGet, tokenEnv, "--record", log, "--allow", "env=ARV_TOKEN", "--allow", "net=127.0.0.1")
	if rec.code != 0 || rec.stdout != "200\nok /api\n" || rec.stderr != "" {
		t.Fatalf("record\n%s", rec)
	}
	if got := s.got(); len(got) != 1 || got[0] != "/api Bearer "+p10Canary {
		t.Fatalf("the server got %q", got)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	noCanaryIn(t, "the log", string(b))
	if !strings.Contains(string(b), `"res":{"secret":"sha256:`) || !strings.Contains(string(b), `"Authorization",{"secret":"sha256:`) {
		t.Fatalf("the log lacks the digests:\n%s", b)
	}
	rep := secretRun(t, dir, s.URL, p10SecretGet, nil, "--replay", log)
	if rep.code != 0 || rep.stdout != rec.stdout || len(s.got()) != 1 {
		t.Fatalf("replay: %d requests\n%s", len(s.got()), rep)
	}
}

// Every way to print, encode, compare or write the secret is an error
// that names the place, not the text. A denial names the variable only.
func TestP10SecretRefusals(t *testing.T) {
	t.Parallel()
	s := newSecretServer(t)
	refused := "a secret cannot be shown, compared or turned into text"
	for _, tt := range []struct{ src, want string }{
		{`puts(s)`, "puts: " + refused},
		{`puts("v=${s}")`, "str: " + refused},
		{`puts(json({"t": [s]}))`, "json: " + refused},
		{`puts(s == "` + p10Canary + `")`, "SECRET == STRING: " + refused},
		{`write_file("out.txt", "x" + s)`, "write_file: text must be STRING, got SECRET"},
		{`error(s)`, "error: message must be STRING, got SECRET"},
		{`http({"url": "{{URL}}/api", "body": s})`, "http: body must be STRING, got SECRET"},
		{`len(s)`, "argument to `len` not supported, got SECRET"},
	} {
		dir := t.TempDir()
		src := `let s = secret_env("ARV_TOKEN");` + "\n" + tt.src
		res := secretRun(t, dir, s.URL, src, tokenEnv, "--allow", "env=ARV_TOKEN", "--allow", "fs_write=out.txt", "--allow", "net=127.0.0.1")
		if res.code != 1 || !strings.Contains(res.stderr, tt.want) {
			t.Errorf("%s\n%s", tt.src, res)
		}
		if _, err := os.Stat(filepath.Join(dir, "out.txt")); err == nil {
			t.Errorf("%s: a file was written", tt.src)
		}
	}
	res := secretRun(t, t.TempDir(), s.URL, p10SecretGet, tokenEnv, "--allow", "net=127.0.0.1")
	if res.code != 1 || !strings.Contains(res.stderr, `capability denied: env("ARV_TOKEN")`) {
		t.Fatalf("%s", res)
	}
	if len(s.got()) != 0 {
		t.Fatalf("a request was sent: %q", s.got())
	}
}

// A 307 or 308 to another host: the request follows (both hosts are
// granted), and Go drops Authorization on the way, as for a string.
func TestP10SecretRedirectDropsTheHeader(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"307", "308"} {
		s := newSecretServer(t)
		src := `let s = secret_env("ARV_TOKEN");
puts(http({"url": "{{URL}}/r` + code + `", "headers": {"Authorization": "Bearer " + s}})["body"]);`
		res := secretRun(t, t.TempDir(), s.URL, src, tokenEnv, "--allow", "env=ARV_TOKEN", "--allow", "net=127.0.0.1", "--allow", "net=localhost")
		if res.code != 0 || res.stdout != "ok /seen\n" {
			t.Fatalf("%s\n%s", code, res)
		}
		if got := s.got(); len(got) != 2 || got[0] != "/r"+code+" Bearer "+p10Canary || got[1] != "/seen " {
			t.Fatalf("%s: the server got %q", code, got)
		}
	}
}

// arv check names the variable secret_env reads.
func TestP10SecretCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "main.arv")
	mustWrite(t, script, `let t = secret_env("GH_TOKEN");
http({"url": "https://api.github.com/user", "headers": {"Authorization": "Bearer " + t}});
`)
	res := logRun(t, dir, "check", script)
	if want := "--allow net=api.github.com:443\n--allow env=GH_TOKEN\n"; res.code != 0 || res.stdout != want {
		t.Fatalf("want %q\n%s", want, res)
	}
}
