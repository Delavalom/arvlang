// Command standin is a stand-in for the Anthropic Messages API, for the
// examples. It answers each request from a script of rules, so a demo can
// record a run with no API key and no real model. The recorded log then
// replays offline (arv run --replay), as any log does.
//
//	go run ./examples/standin -rules examples/triage/model.json
//	# prints: ARV_ANTHROPIC_URL=http://127.0.0.1:PORT/v1/messages
//
// Point arv at it with that variable and any non-empty ANTHROPIC_API_KEY.
// It is a test hook: arv accepts an http URL there only for a loopback
// address.
//
// A rules file is JSON:
//
//	{"rules": [
//	  {"when": "tool_result", "text": "Done."},
//	  {"when": "Lisbon", "tools": [{"name": "weather", "input": {"city": "Lisbon"}}]}
//	 ],
//	 "default": {"text": "I don't know."}}
//
// Each request is answered by the first rule whose every "when" string
// (a string, or an array of strings) is in the request body, else by
// "default". A rule replies with text, or asks for tools (tool_use blocks).
// An agent's later turns carry the earlier tool results, so put rules for
// later turns first. "in" and "out" set the usage it reports (default 100
// and 20), "delay_ms" holds the reply back, and "status" with "error"
// sends an API error instead. "$KEY" in a rule's text is replaced by the
// request's x-api-key header, so a demo can script a reply that echoes
// the key (arv refuses it).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// Tool is one tool_use block a rule asks for.
type Tool struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// Rule is one scripted answer.
type Rule struct {
	When    whenList `json:"when"`
	Text    string   `json:"text"`
	Tools   []Tool   `json:"tools"`
	In      int      `json:"in"`
	Out     int      `json:"out"`
	DelayMS int      `json:"delay_ms"`
	Status  int      `json:"status"`
	Error   string   `json:"error"`
}

// whenList reads "when" as one string or an array of strings.
type whenList []string

func (w *whenList) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*w = whenList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return fmt.Errorf(`"when" must be a string or an array of strings`)
	}
	*w = many
	return nil
}

// Rules is a rules file.
type Rules struct {
	Rules   []Rule `json:"rules"`
	Default *Rule  `json:"default"`
}

func (r Rule) matches(body string) bool {
	for _, s := range r.When {
		if !strings.Contains(body, s) {
			return false
		}
	}
	return true
}

// pick is the rule that answers body.
func (rs Rules) pick(body string) Rule {
	for _, r := range rs.Rules {
		if r.matches(body) {
			return r
		}
	}
	if rs.Default != nil {
		return *rs.Default
	}
	return Rule{Text: "(the stand-in has no rule for this request)"}
}

// reply renders r as a Messages API response; n numbers its tool_use ids.
func (r Rule) reply(n int64) (int, []byte) {
	if r.Status != 0 && r.Status != http.StatusOK {
		b, _ := json.Marshal(map[string]any{
			"type":  "error",
			"error": map[string]string{"type": "api_error", "message": r.Error},
		})
		return r.Status, b
	}
	in, out := r.In, r.Out
	if in == 0 {
		in = 100
	}
	if out == 0 {
		out = 20
	}
	var content []map[string]any
	stop := "end_turn"
	if r.Text != "" || len(r.Tools) == 0 {
		content = append(content, map[string]any{"type": "text", "text": r.Text})
	}
	for i, t := range r.Tools {
		input := t.Input
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		content = append(content, map[string]any{
			"type": "tool_use", "id": fmt.Sprintf("toolu_%d_%d", n, i), "name": t.Name, "input": input,
		})
		stop = "tool_use"
	}
	b, _ := json.Marshal(map[string]any{
		"content":     content,
		"stop_reason": stop,
		"usage":       map[string]int{"input_tokens": in, "output_tokens": out},
	})
	return http.StatusOK, b
}

// Handler serves rs as the Messages API.
func Handler(rs Rules) http.Handler {
	var n atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(req.Body, 16<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r := rs.pick(string(body))
		if k := req.Header.Get("x-api-key"); k != "" {
			r.Text = strings.ReplaceAll(r.Text, "$KEY", k)
		}
		if r.DelayMS > 0 {
			select {
			case <-time.After(time.Duration(r.DelayMS) * time.Millisecond):
			case <-req.Context().Done():
				return
			}
		}
		status, out := r.reply(n.Add(1))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(out)
	})
}

// Load reads a rules file.
func Load(path string) (Rules, error) {
	var rs Rules
	b, err := os.ReadFile(path)
	if err != nil {
		return rs, err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rs); err != nil {
		return rs, fmt.Errorf("%s: %w", path, err)
	}
	return rs, nil
}

func main() {
	rules := flag.String("rules", "", "the rules file (JSON)")
	addr := flag.String("addr", "127.0.0.1:0", "the loopback address to listen on")
	flag.Parse()
	if *rules == "" {
		fmt.Fprintln(os.Stderr, "usage: standin -rules FILE [-addr 127.0.0.1:PORT]")
		os.Exit(2)
	}
	rs, err := Load(*rules)
	if err != nil {
		log.Fatal(err)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("ARV_ANTHROPIC_URL=http://%s/v1/messages\n", ln.Addr())
	log.Fatal(http.Serve(ln, Handler(rs)))
}
