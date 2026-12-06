package arv

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

const (
	secretCanary = "tok-CANARY-p10-log-91be"
	secretVar    = "ARV_P10_LOG_TOKEN"
)

// tokenServer answers "ok <path>" and records each request's path and
// Authorization header. It never echoes the header.
func tokenServer(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		fmt.Fprintf(w, "ok %s", r.URL.Path)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

const secretSrc = `let s = secret_env("` + secretVar + `");
let get = fn(p) { http({"url": "%s" + p, "headers": {"Authorization": "Bearer " + s}})["body"] };
puts(get("/one"));
puts(get("/two"));`

func secretCaps() []runtime.Capability {
	return append([]runtime.Capability{{Kind: runtime.Env, Scope: secretVar}}, loopback...)
}

func noSecretIn(t *testing.T, where string, b []byte) {
	t.Helper()
	if strings.Contains(string(b), secretCanary) {
		t.Fatalf("%s holds the secret:\n%s", where, b)
	}
}

// I7 without the text: the log holds secret_env's SHA-256 and the header's
// digest, never the token; a replay with the variable unset prints the
// same and sends nothing.
func TestSecretIsLoggedAsItsHash(t *testing.T) {
	t.Setenv(secretVar, secretCanary)
	srv, seen := tokenServer(t)
	src := fmt.Sprintf(secretSrc, srv.URL)
	out, log, err := recordRun(t, src, Options{Caps: secretCaps()})
	if err != nil || out != "ok /one\nok /two\n" {
		t.Fatalf("record: %v, %q", err, out)
	}
	if got := seen(); len(got) != 2 || got[0] != "/one Bearer "+secretCanary || got[1] != "/two Bearer "+secretCanary {
		t.Fatalf("the server saw %q", got)
	}
	noSecretIn(t, "the log", log)
	// secret_env charges the text and one part; the record says so, and a
	// replay charges what the record says.
	_, rec, _ := strings.Cut(string(log), fmt.Sprintf(`"kind":"secret_env","req":["%s"],`, secretVar))
	rec, _, _ = strings.Cut(rec, "\n")
	if !strings.Contains(rec, fmt.Sprintf(`"charged":%d,`, len(secretCanary)+value.SecretPartSize)) {
		t.Errorf("the secret_env record is not as expected:\n%s", log)
	}
	sum := sha256.Sum256([]byte(secretCanary))
	header := value.JoinSecret(&value.String{Value: "Bearer "}, value.NewSecret(secretCanary)).DigestText()
	for _, want := range []string{`"secret":"sha256:` + hex.EncodeToString(sum[:]) + `"`, `["Authorization",{"secret":"` + header + `"}]`} {
		if !strings.Contains(string(log), strings.ReplaceAll(want, `"`, `\"`)) && !strings.Contains(string(log), want) {
			t.Errorf("the log lacks %s:\n%s", want, log)
		}
	}
	t.Setenv(secretVar, "")
	replayed, err := replayRun(t, src, log)
	if err != nil || replayed != out || len(seen()) != 2 {
		t.Fatalf("replay: %v, %d requests, %q", err, len(seen()), replayed)
	}
}

// A replay whose request differs diverges, and the message shows the
// digests on both sides, never the text.
func TestSecretReplayDivergesByDigest(t *testing.T) {
	t.Setenv(secretVar, secretCanary)
	srv, _ := tokenServer(t)
	src := fmt.Sprintf(secretSrc, srv.URL)
	_, log, err := recordRun(t, src, Options{Caps: secretCaps()})
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []string{
		strings.Replace(src, `"Bearer " + s`, `"Token " + s`, 1),
		strings.Replace(src, `"Bearer " + s`, `"Bearer " + secret("`+secretCanary+`x")`, 1),
		strings.Replace(src, `"Bearer " + s`, `"Bearer `+secretCanary+`"`, 1),
	} {
		_, err := replayRun(t, changed, log)
		var ae *Error
		if err == nil || !errorsAs(err, &ae) || ae.Kind != runtime.KindReplay {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(err.Error(), `{"secret":"sha256:`) {
			t.Fatalf("the divergence does not show the logged digest: %s", err)
		}
		if strings.Contains(changed, "secret(") {
			noSecretIn(t, "the divergence", []byte(err.Error()))
		}
	}
}

// A resumed run reads the variable again: the request after the crash
// goes out with the token. If the variable changed, that request fails
// with kind replay instead, and nothing is sent.
func TestSecretResumeReadsTheVariableAgain(t *testing.T) {
	t.Setenv(secretVar, secretCanary)
	srv, seen := tokenServer(t)
	src := fmt.Sprintf(secretSrc, srv.URL)
	_, log, err := recordRun(t, src, Options{Caps: secretCaps()})
	if err != nil {
		t.Fatal(err)
	}
	crashed := cutAfter(t, log, "/one")
	out, resumed, err := resumeRun(t, src, crashed, secretCaps())
	if err != nil || out != "ok /one\nok /two\n" {
		t.Fatalf("resume: %v, %q", err, out)
	}
	if got := seen(); len(got) != 3 || got[2] != "/two Bearer "+secretCanary {
		t.Fatalf("the server saw %q", got)
	}
	noSecretIn(t, "the resumed log", resumed)

	for _, now := range []string{"", "another-value"} {
		t.Setenv(secretVar, now)
		out, _, err := resumeRun(t, src, crashed, secretCaps())
		var ae *Error
		if err == nil || !errorsAs(err, &ae) || ae.Kind != runtime.KindReplay || !strings.Contains(err.Error(), "knows only the hash") {
			t.Fatalf("%q: %v, %q", now, err, out)
		}
		if strings.Contains(err.Error(), "another-value") {
			t.Fatalf("the error holds the variable: %s", err)
		}
		if len(seen()) != 3 {
			t.Fatalf("%q: a request was sent", now)
		}
	}
}
