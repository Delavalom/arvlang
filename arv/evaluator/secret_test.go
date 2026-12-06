package evaluator

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

// canaryToken is the secret the tests try to leak. It must never appear in
// a result, an error, output or a model request.
const canaryToken = "tok-CANARY-p10-5ec7e7"

const tokenVar = "ARV_P10_SECRET_TOKEN"

// secretPrelude binds s to the canary, read with secret_env.
const secretPrelude = `let s = secret_env("` + tokenVar + `");` + "\n"

func envGrant(t *testing.T) runtime.Capability { return grant(t, runtime.Env, tokenVar) }

// noCanary fails if text holds the canary token.
func noCanary(t *testing.T, where, text string) {
	t.Helper()
	if strings.Contains(text, canaryToken) {
		t.Fatalf("%s holds the secret: %s", where, text)
	}
}

// headerServer records the Authorization header of every request and
// answers "ok": a server that echoed it would put it in the result.
func headerServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// Every place a secret's text could be shown, compared, measured or sent
// (but a request header) refuses it, with an error that does not hold it.
func TestSecretIsRefusedEverywhereButAHeader(t *testing.T) {
	t.Setenv(tokenVar, canaryToken)
	refused := ": a secret cannot be shown, compared or turned into text"
	for _, tt := range []struct{ src, want string }{
		{`puts(s)`, "puts" + refused},
		{`puts("a", [1, {"k": s}])`, "puts" + refused},
		{`str(s)`, "str" + refused},
		{`"x ${s} y"`, "str" + refused},
		{`json(s)`, "json" + refused},
		{`json({"a": [1, s]})`, "json" + refused},
		{`s == s`, "SECRET == SECRET" + refused},
		{`s != "x"`, "SECRET != STRING" + refused},
		{`"` + canaryToken + `" == s`, "STRING == SECRET" + refused},
		{`s < s`, "SECRET < SECRET" + refused},
		{`s + 1`, "type mismatch: SECRET + INTEGER"},
		{`-s`, "unknown operator: -SECRET"},
		{`s[0]`, "index operator not supported: SECRET"},
		{`{s: 1}`, "unusable as hash key: SECRET"},
		{`len(s)`, "argument to `len` not supported, got SECRET"},
		{`split(s, "-")`, "split: want (STRING, STRING), got (SECRET, STRING)"},
		{`lines(s)`, "lines: argument must be STRING, got SECRET"},
		{`error(s)`, "error: message must be STRING, got SECRET"},
		{`write_file("x.txt", s)`, "write_file: text must be STRING, got SECRET"},
		{`http_get(s)`, "http_get: argument must be STRING, got SECRET"},
		{`http({"url": s})`, "http: url must be STRING, got SECRET"},
		{`http({"url": "http://127.0.0.1:1/", "body": "x" + s})`, "http: body must be STRING, got SECRET"},
		{`http({"url": "http://127.0.0.1:1/", "method": s})`, "http: method must be STRING, got SECRET"},
		{`secret_env(s)`, "secret_env: argument must be STRING, got SECRET"},
		{`getenv(s)`, "getenv: argument must be STRING, got SECRET"},
		{`parse_json(s)`, "parse_json"},
		{`ask("anthropic:claude-haiku-5-5", s)`, "ask: a secret is never sent to a model"},
		{`ask(s, "q")`, "ask: a secret is never sent to a model"},
		{`agent("anthropic:claude-haiku-5-5", "g" + s, {})`, "agent: a secret is never sent to a model"},
		{`agent("anthropic:claude-haiku-5-5", "g", {}, {"t": s})`, "agent: a secret is never sent to a model"},
	} {
		got, out := runWith(t, secretPrelude+tt.src, envGrant(t))
		e, ok := got.(*value.Error)
		if !ok || !strings.Contains(e.Message, tt.want) {
			t.Errorf("%s = %s, want an error with %q", tt.src, got.Inspect(), tt.want)
			continue
		}
		noCanary(t, tt.src+": the error", e.Message)
		noCanary(t, tt.src+": the output", out)
	}
}

// A secret can be held and passed around: let, arrays, hashes, a spawn's
// argument and an await's result, a function's return. Only + joins it,
// and its type is SECRET throughout.
func TestSecretCanBePassedAround(t *testing.T) {
	t.Setenv(tokenVar, canaryToken)
	srv, got := headerServer(t)
	src := secretPrelude + `let h = {"a": [s]};
let pass = fn(v) { [v, "Bearer " + v] };
let r = await spawn pass(h["a"][0]) with [net("127.0.0.1")];
let resp = http({"url": "` + srv.URL + `", "headers": {"Authorization": r[1], "X-B": "b"}});
[resp["status"], resp["body"], len(r)]`
	res, out := runWith(t, src, envGrant(t), grant(t, runtime.Net, "127.0.0.1"))
	if res.Inspect() != "[200, ok, 2]" || out != "" {
		t.Fatalf("got %s, %q", res.Inspect(), out)
	}
	if h := got(); len(h) != 1 || h[0] != "Bearer "+canaryToken {
		t.Fatalf("the server got %q", h)
	}
}

// secret(s) wraps a string in hand; secret of a secret is itself; the
// grant is env(name), as getenv's.
func TestSecretBuiltins(t *testing.T) {
	t.Setenv(tokenVar, canaryToken)
	for _, tt := range []struct{ src, want string }{
		{`let a = secret("x"); [a, secret(a), a + "y", "y" + a + a]`, "[<secret>, <secret>, <secret>, <secret>]"},
		{`secret(1)`, "ERROR: secret: argument must be STRING, got INTEGER"},
		{`secret()`, "ERROR: secret: want 1 argument, got 0"},
		{`secret_env("A", "B")`, "ERROR: secret_env: want 1 argument, got 2"},
		{`secret_env("")`, "ERROR: secret_env: env: empty scope"},
	} {
		if got, _ := runWith(t, tt.src, envGrant(t)); got.Inspect() != tt.want {
			t.Errorf("%s = %s, want %s", tt.src, got.Inspect(), tt.want)
		}
	}
	got, _ := runWith(t, `secret_env("`+tokenVar+`")`)
	wantDenied(t, got, `env("`+tokenVar+`")`)
	noCanary(t, "the denial", got.Inspect())
}

// A secret in a header goes out as its text; a value with no grant for
// the host goes nowhere. Header checks apply to the text, and their errors
// do not quote it.
func TestSecretHeaderIsSent(t *testing.T) {
	t.Setenv(tokenVar, canaryToken)
	t.Setenv("ARV_P10_BAD", "a\r\nX-Evil: 1")
	srv, got := headerServer(t)
	send := `http({"url": "` + srv.URL + `", "headers": {"Authorization": "Bearer " + s}})["body"]`
	if res, _ := runWith(t, secretPrelude+send, envGrant(t), grant(t, runtime.Net, "127.0.0.1")); res.Inspect() != "ok" {
		t.Fatalf("got %s", res.Inspect())
	}
	res, _ := runWith(t, secretPrelude+send, envGrant(t))
	wantDenied(t, res, `net("127.0.0.1:`)
	bad := `http({"url": "` + srv.URL + `", "headers": {"Authorization": secret_env("ARV_P10_BAD")}})`
	res, _ = runWith(t, bad, grant(t, runtime.Env, "ARV_P10_BAD"), grant(t, runtime.Net, "127.0.0.1"))
	if !strings.Contains(res.Inspect(), `header "Authorization": value has CR, LF`) || strings.Contains(res.Inspect(), "Evil") {
		t.Fatalf("got %s", res.Inspect())
	}
	if h := got(); len(h) != 1 || h[0] != "Bearer "+canaryToken {
		t.Fatalf("the server got %q", h)
	}
}
