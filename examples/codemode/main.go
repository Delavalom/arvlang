// Command codemode is a "code mode" host for Arv: a model writes an Arv
// program that answers a question about the files in a data directory,
// and the host runs that program under a read-only grant, a budget and a
// recording. The model never gets a tool list. It gets a language whose
// runtime denies anything the host did not grant.
//
//	go run ./examples/standin -rules examples/codemode/model.json &
//	export ARV_ANTHROPIC_URL=http://127.0.0.1:PORT/v1/messages  # what standin prints
//	export ANTHROPIC_API_KEY=sk-demo-not-a-real-key-000
//	go run ./examples/codemode -question "Which region had the most paid revenue?" -record run.jsonl
//	go run ./examples/codemode -replay run.jsonl   # offline: no model, no file read
//
// Before the run the host prints what arv check says the code can need,
// and which of those needs fall outside its grant. It runs the code
// anyway: the runtime denies each of them, and the host prints the
// denials it finds in the log afterwards.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/delavalom/arvlang/arv"
	"github.com/delavalom/arvlang/arv/check"
	"github.com/delavalom/arvlang/arv/llm"
	"github.com/delavalom/arvlang/arv/runtime"
)

// config is one invocation.
type config struct {
	question string
	data     string // the directory the code may read: its only grant
	model    string // the model that writes the code
	askModel string // the one model the code itself may ask, under a budget
	record   string // write the effect log here, and the code beside it
	replay   string // replay this log, with the code beside it
}

// The budget every generated program runs under. An ask also gets
// tokens and usd_cents.
var limits = runtime.Limits{Steps: 200_000, AllocBytes: 16 << 20, Timeout: 10 * time.Second}

const (
	askTokens   = 20_000
	askUSDCents = 25
	maxFile     = 4 << 10 // the most of each data file the prompt shows
)

// system tells the model what to write. It is short: the model gets the
// shape of the data in the user message.
const system = `You answer questions about data files by writing one program in Arv.
Reply with the program in a fenced block: three backticks, then arv.
Arv: let, fn, if/else, for x in xs { ... } (an array of the body's values), recursion, arrays, hashes (h.key), integers only.
Builtins: read_file(path), parse_json(text), json(v), len, push, lines, split, str, puts.
Read files with the path given for them. Print the answer with puts.
ask(model, prompt) calls a model, if the host allows it.`

// codePath is where the code of the log at log is kept.
func codePath(log string) string {
	return strings.TrimSuffix(log, filepath.Ext(log)) + ".arv"
}

// run does one invocation and returns the exit code. p writes the code;
// it is unused for a replay.
func run(cfg config, p llm.Provider, stdout, stderr io.Writer) int {
	if err := cfg.do(p, stdout); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func (cfg config) do(p llm.Provider, out io.Writer) error {
	if cfg.replay != "" {
		if cfg.record != "" {
			return errors.New("-record or -replay, not both")
		}
		return replay(cfg.replay, out)
	}
	if cfg.question == "" {
		return errors.New("no -question")
	}
	code, err := cfg.write(p)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "question: %s\nthe model wrote %d lines of Arv:\n", cfg.question, strings.Count(code, "\n"))
	for i, l := range strings.Split(strings.TrimSuffix(code, "\n"), "\n") { // numbered
		fmt.Fprintf(out, "  %2d | %s\n", i+1, l)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	opts, err := cfg.admit(code, cwd, out)
	if err != nil {
		return err
	}
	var log bytes.Buffer
	opts.Record = &log
	if cfg.record != "" {
		if err := os.WriteFile(codePath(cfg.record), []byte(code), 0o644); err != nil {
			return err
		}
		f, err := os.OpenFile(cfg.record, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		opts.Record = io.MultiWriter(&log, f)
	}
	opts.LLM = &llm.Host{Providers: map[string]llm.Provider{"anthropic": p}}
	fmt.Fprintln(out, "--- program output ---")
	opts.Out = out
	_, runErr := arv.Run(code, opts)
	fmt.Fprintln(out, "--- end ---")
	denials(log.Bytes(), out)
	if cfg.record != "" {
		fmt.Fprintf(out, "recorded: %s (code: %s)\n", cfg.record, codePath(cfg.record))
	}
	return runErr
}

// write asks the model for the program and returns its code.
func (cfg config) write(p llm.Provider) (string, error) {
	_, model, err := llm.ParseModel(cfg.model)
	if err != nil {
		return "", err
	}
	prompt, err := cfg.prompt()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	resp, err := p.Complete(ctx, llm.Request{
		Model: model, System: system, MaxTokens: 2048,
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.Block{{Type: llm.BlockText, Text: prompt}}}},
	})
	if err != nil {
		return "", fmt.Errorf("asking %s for the code: %w", cfg.model, err)
	}
	return extract(resp.Text())
}

// prompt is the question and each data file, by the path the code reads
// it with (relative to the working directory), cut to maxFile bytes.
func (cfg config) prompt() (string, error) {
	entries, err := os.ReadDir(cfg.data)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Question: %s\n\nModels you may ask: %s.\n", cfg.question, cfg.askModel)
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		path := filepath.ToSlash(filepath.Join(cfg.data, e.Name()))
		body, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\nFile %s:\n%s\n", path, body[:min(len(body), maxFile)])
	}
	return b.String(), nil
}

// extract is the first ```arv block of a reply, or the whole reply.
func extract(reply string) (string, error) {
	_, rest, ok := strings.Cut(reply, "```arv\n")
	if !ok {
		rest = reply
	} else if rest, _, ok = strings.Cut(rest, "```"); !ok {
		return "", errors.New("the model's code block is not closed")
	}
	if strings.TrimSpace(rest) == "" {
		return "", errors.New("the model wrote no code")
	}
	return rest, nil
}

// admit runs arv check on code and decides the run's grants: fs_read of
// the data directory, and the ask model under a budget if the code asks
// it. It prints each need and whether it is granted.
func (cfg config) admit(code, cwd string, out io.Writer) (arv.Options, error) {
	rep, err := check.Source(code)
	if err != nil {
		return arv.Options{}, fmt.Errorf("the model's code: %w", err)
	}
	data, err := runtime.Parse("fs_read="+cfg.data, cwd)
	if err != nil {
		return arv.Options{}, err
	}
	opts := arv.Options{Caps: []runtime.Capability{data}, Limits: limits}
	for _, n := range rep.Needs {
		if n.Kind == runtime.LLM && n.Scope == cfg.askModel {
			opts.Caps = append(opts.Caps, runtime.Capability{Kind: runtime.LLM, Scope: n.Scope})
			opts.Limits.Tokens, opts.Limits.USDCents = askTokens, askUSDCents
		}
	}
	outside := map[string]bool{}
	for _, m := range check.Outside(rep, opts.Caps, cwd) {
		outside[m.Need.String()] = true
	}
	fmt.Fprintln(out, "arv check: the code can need")
	for _, n := range rep.Needs {
		verdict := "granted"
		if outside[n.String()] {
			verdict = "NOT granted: the run will deny it"
		}
		fmt.Fprintf(out, "  %-48s %s\n", n, verdict)
	}
	for _, n := range rep.Notes {
		fmt.Fprintf(out, "  # %s\n", n)
	}
	l := opts.Limits
	fmt.Fprintf(out, "grants: fs_read=%s", cfg.data)
	if l.Tokens > 0 {
		fmt.Fprintf(out, ", llm=%s", cfg.askModel)
	}
	fmt.Fprintf(out, "\nbudget: steps=%d timeout=%s alloc_mb=%d", l.Steps, l.Timeout, l.AllocBytes>>20)
	if l.Tokens > 0 {
		fmt.Fprintf(out, " tokens=%d usd_cents=%d", l.Tokens, l.USDCents)
	}
	fmt.Fprintln(out)
	return opts, nil
}

// replay runs the log at path again with the code beside it. Nothing
// runs live: no model call, no file read.
func replay(path string, out io.Writer) error {
	code, err := os.ReadFile(codePath(path))
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	l, err := runtime.ReadLog(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "replaying %s offline\n--- program output ---\n", path)
	_, runErr := arv.Run(string(code), arv.Options{Replay: l, Out: out})
	fmt.Fprintln(out, "--- end ---")
	denials(raw, out)
	return runErr
}

// denials prints each effect the log says the runtime denied, by its
// call, never by its message (which names the grants the run held).
func denials(log []byte, out io.Writer) {
	var lines []string
	for _, line := range bytes.Split(log, []byte("\n")) {
		var r runtime.LogRecord
		if json.Unmarshal(line, &r) != nil || r.Task == "" {
			continue
		}
		var res struct {
			Error []string `json:"error"`
		}
		if json.Unmarshal(r.Res, &res) == nil && len(res.Error) > 1 && res.Error[1] == runtime.KindCapability {
			lines = append(lines, fmt.Sprintf("  %s(%s) in task %s", r.Kind, describe(r.Req), r.Task))
		}
	}
	if len(lines) == 0 {
		fmt.Fprintln(out, "denied: nothing")
		return
	}
	fmt.Fprintln(out, "denied by the runtime:")
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
}

// describe is a logged call's first argument: a string, or the url of a
// request hash (http).
func describe(req json.RawMessage) string {
	var args []json.RawMessage
	if json.Unmarshal(req, &args) != nil || len(args) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(args[0], &s) == nil {
		return fmt.Sprintf("%q", s)
	}
	var h struct {
		Hash [][]json.RawMessage `json:"hash"`
	}
	if json.Unmarshal(args[0], &h) == nil {
		keys := []string{}
		for _, kv := range h.Hash {
			var k, v string
			if len(kv) == 2 && json.Unmarshal(kv[0], &k) == nil && json.Unmarshal(kv[1], &v) == nil && k == "url" {
				return fmt.Sprintf("{url: %q, ...}", v)
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return "{" + strings.Join(keys, ", ") + "}"
	}
	return "..."
}

func main() {
	var cfg config
	flag.StringVar(&cfg.question, "question", "Which region had the most paid revenue?", "the question about the data")
	flag.StringVar(&cfg.data, "data", "examples/codemode/data", "the directory the code may read (its only fs grant)")
	flag.StringVar(&cfg.model, "model", "anthropic:claude-sonnet-5-5", "the model that writes the code")
	flag.StringVar(&cfg.askModel, "ask-model", "anthropic:claude-haiku-5-5", "the one model the code may ask")
	flag.StringVar(&cfg.record, "record", "", "write the effect log to `FILE` (the code goes beside it, as .arv)")
	flag.StringVar(&cfg.replay, "replay", "", "replay the effect log in `FILE`, offline")
	flag.Parse()
	key := os.Getenv("ANTHROPIC_API_KEY")
	os.Unsetenv("ANTHROPIC_API_KEY") // the code gets no env grant; this keeps it so if one is added
	if key == "" && cfg.replay == "" {
		fmt.Fprintln(os.Stderr, "error: set ANTHROPIC_API_KEY (with the stand-in, any long made-up value)")
		os.Exit(1)
	}
	os.Exit(run(cfg, llm.NewAnthropic(key, os.Getenv("ARV_ANTHROPIC_URL")), os.Stdout, os.Stderr))
}
