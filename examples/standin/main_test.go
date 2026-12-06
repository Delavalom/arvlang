package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
