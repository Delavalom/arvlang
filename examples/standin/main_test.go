package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, h http.Handler, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body)))
	b, _ := io.ReadAll(rec.Result().Body)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("reply is not JSON: %s", b)
	}
	return rec.Code, m
}

func TestFirstMatchingRuleAnswers(t *testing.T) {
	rs := Rules{
		Rules: []Rule{
			{When: whenList{"tool_result", "Lisbon"}, Text: "done"},
			{When: whenList{"Lisbon"}, Tools: []Tool{{Name: "weather", Input: json.RawMessage(`{"city":"Lisbon"}`)}}},
		},
		Default: &Rule{Text: "fallback"},
	}
	h := Handler(rs)
	_, m := post(t, h, `{"messages":[{"content":"Lisbon?"}]}`)
	if m["stop_reason"] != "tool_use" {
		t.Fatalf("first turn: %v", m)
	}
	_, m = post(t, h, `{"messages":["Lisbon", {"type":"tool_result"}]}`)
	if m["stop_reason"] != "end_turn" || !strings.Contains(toJSON(m), `"done"`) {
		t.Fatalf("second turn: %v", m)
	}
	_, m = post(t, h, `{"messages":["Porto"]}`)
	if !strings.Contains(toJSON(m), "fallback") {
		t.Fatalf("default: %v", m)
	}
}

func TestErrorRule(t *testing.T) {
	code, m := post(t, Handler(Rules{Default: &Rule{Status: 529, Error: "overloaded"}}), `{}`)
	if code != 529 || m["type"] != "error" {
		t.Fatalf("got %d %v", code, m)
	}
}

func TestWhenTakesAStringOrAnArray(t *testing.T) {
	var r Rule
	if err := json.Unmarshal([]byte(`{"when":"a"}`), &r); err != nil || len(r.When) != 1 {
		t.Fatalf("string: %v %v", r.When, err)
	}
	if err := json.Unmarshal([]byte(`{"when":["a","b"]}`), &r); err != nil || len(r.When) != 2 {
		t.Fatalf("array: %v %v", r.When, err)
	}
	if err := json.Unmarshal([]byte(`{"when":3}`), &r); err == nil {
		t.Fatal("a number was accepted")
	}
}

func toJSON(m map[string]any) string { b, _ := json.Marshal(m); return string(b) }

// A "$KEY" in a rule's text is the request's x-api-key header, so a demo can
// script a reply that echoes the key without knowing it.
func TestKeyPlaceholderEchoesTheRequestKey(t *testing.T) {
	h := Handler(Rules{Default: &Rule{Text: "debug: $KEY"}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{}`))
	req.Header.Set("x-api-key", "sk-demo-xyz")
	h.ServeHTTP(rec, req)
	if b, _ := io.ReadAll(rec.Result().Body); !strings.Contains(string(b), `"debug: sk-demo-xyz"`) {
		t.Fatalf("reply: %s", b)
	}
	// With no key header, the placeholder is left as written.
	_, m := post(t, h, `{}`)
	if !strings.Contains(toJSON(m), `debug: $KEY`) {
		t.Fatalf("no header: %v", m)
	}
}

// -log writes one line per request as it arrives, and -hang N leaves the
// Nth request unanswered until its client goes away. A held request takes
// no tool_use id, so the next reply numbers its ids as if it had not come.
func TestLogAndHang(t *testing.T) {
	var log strings.Builder
	rs := Rules{Rules: []Rule{{When: whenList{"weather"}, Tools: []Tool{{Name: "weather"}}}}, Default: &Rule{Text: "hi"}}
	srv := httptest.NewServer(Serve(rs, Options{Log: &log, Hang: 2}))
	defer srv.Close()
	send := func(body string, timeout time.Duration) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}
	if out, err := send(`{"a":"weather"}`, 10*time.Second); err != nil || !strings.Contains(out, "toolu_1_0") {
		t.Fatalf("request 1: %q %v", out, err)
	}
	if out, err := send(`{"a":"weather"}`, 300*time.Millisecond); err == nil {
		t.Fatalf("request 2 was answered: %q", out)
	}
	if out, err := send(`{"a":"weather"}`, 10*time.Second); err != nil || !strings.Contains(out, "toolu_2_0") {
		t.Fatalf("request 3: %q %v", out, err)
	}
	if _, err := send(`{}`, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(`{"a":"weather"}`))
	h := hex.EncodeToString(sum[:])[:12]
	want := "request 1 sha256=" + h + " rule=1\n" +
		"request 2 sha256=" + h + " rule=1 held\n" +
		"request 3 sha256=" + h + " rule=1\n" +
		"request 4 sha256=44136fa355b3 default\n"
	if log.String() != want {
		t.Fatalf("log:\n%s\nwant:\n%s", log.String(), want)
	}
}
