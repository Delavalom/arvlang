// Command runbook is a Go host for Arv that runs a rollout runbook
// (runbook.arv) against a fake cluster, with a human approval before each
// apply. It adds three host effects:
//
//	k8s_plan(ns, manifest)   what an apply would change; needs k8s(ns)
//	k8s_apply(ns, manifest)  applies it; needs k8s(ns)
//	approve(role, summary)   asks a person in role; needs approver(role)
//
// approve asks on the terminal (y/N), or takes the next line of
// -answers FILE. It returns true or false, and the log records the call
// like any effect, so the log is the audit trail (-audit prints it), a
// replay asks nobody, and a resume after a crash does not ask again for
// an approval that was answered.
//
//	go run ./examples/runbook -record run.jsonl
//	go run ./examples/runbook -answers examples/runbook/answers-no-prod.txt
//	go run ./examples/runbook -audit run.jsonl
//	go run ./examples/runbook -replay run.jsonl
//	go run ./examples/runbook -resume run.jsonl   # after a crash
//
// -cluster FILE keeps the fake cluster in a JSON file, so a crashed run
// and its resume see the same cluster.
package main

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/delavalom/arvlang/arv"
	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

//go:embed runbook.arv
var script string

// grants are what the host gives the runbook: both namespaces, and the
// right to ask ops. It could not ask another role.
var grants = []runtime.Capability{
	{Kind: "k8s", Scope: "staging"}, {Kind: "k8s", Scope: "prod"}, {Kind: "approver", Scope: "ops"},
}

// beforeApply, when set (only by tests), runs in k8s_apply before the
// cluster changes.
var beforeApply func(ns string)

// cluster is the fake: each namespace's applied manifests, oldest first.
// With a file, every change is saved to it.
type cluster struct {
	mu      sync.Mutex
	file    string
	applied map[string][]string
}

func loadCluster(file string) (*cluster, error) {
	c := &cluster{file: file, applied: map[string][]string{"staging": {"web.yaml@v1"}, "prod": {"web.yaml@v1"}}}
	if file == "" {
		return c, nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	return c, json.Unmarshal(b, &c.applied)
}

func (c *cluster) current(ns string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a := c.applied[ns]; len(a) > 0 {
		return a[len(a)-1]
	}
	return "nothing"
}

func (c *cluster) apply(ns, manifest string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.applied[ns] = append(c.applied[ns], manifest)
	if c.file == "" {
		return nil
	}
	b, err := json.Marshal(c.applied)
	if err != nil {
		return err
	}
	return os.WriteFile(c.file, b, 0o644)
}

func (c *cluster) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var parts []string
	for _, ns := range slices.Sorted(maps.Keys(c.applied)) {
		parts = append(parts, fmt.Sprintf("%s=%v", ns, c.applied[ns]))
	}
	return strings.Join(parts, " ")
}

// strs reads n string arguments.
func strs(a []value.Object, n int) ([]string, error) {
	if len(a) != n {
		return nil, fmt.Errorf("want %d arguments, got %d", n, len(a))
	}
	out := make([]string, n)
	for i, v := range a {
		s, ok := v.(*value.String)
		if !ok {
			return nil, fmt.Errorf("argument %d must be STRING, got %s", i+1, v.Type())
		}
		out[i] = s.Value
	}
	return out, nil
}

// first is every effect's Scope: its first argument.
func first(a []value.Object) (string, error) {
	if len(a) == 0 {
		return "", errors.New("want a scope as the first argument")
	}
	s, err := strs(a[:1], 1)
	if err != nil {
		return "", err
	}
	return s[0], nil
}

// answers hands out the person's answers, one per approval.
type answers struct {
	mu    sync.Mutex
	lines []string // from -answers FILE, in order
	file  string
	from  io.Reader   // or the terminal, read by one goroutine
	once  sync.Once   // starts it
	typed chan string // the lines typed
}

// next is the next answer, or "" once there are none (which is a no).
func (a *answers) next(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.from == nil {
		if len(a.lines) == 0 {
			return "", nil
		}
		l := a.lines[0]
		a.lines = a.lines[1:]
		return l, nil
	}
	a.once.Do(func() {
		a.typed = make(chan string)
		go func() { // lives until the terminal closes: one per process
			sc := bufio.NewScanner(a.from)
			for sc.Scan() {
				a.typed <- strings.TrimSpace(sc.Text())
			}
			close(a.typed)
		}()
	})
	select {
	case l := <-a.typed: // "" once the terminal is closed
		return l, nil
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
}

// host holds the effects' state.
type host struct {
	c      *cluster
	ans    *answers
	prompt io.Writer // where approve asks
}

func (h *host) effects() map[string]arv.Effect {
	return map[string]arv.Effect{
		"k8s_plan":  {Kind: "k8s", Scope: first, Fn: h.plan},
		"k8s_apply": {Kind: "k8s", Scope: first, Fn: h.apply},
		"approve":   {Kind: "approver", Scope: first, Fn: h.approve},
	}
}

func (h *host) plan(t *runtime.Task, a ...value.Object) (value.Object, error) {
	s, err := strs(a, 2)
	if err != nil {
		return nil, err
	}
	now := h.c.current(s[0])
	if now == s[1] {
		return &value.String{Value: "no change"}, nil
	}
	return &value.String{Value: now + " -> " + s[1]}, nil
}

func (h *host) apply(t *runtime.Task, a ...value.Object) (value.Object, error) {
	s, err := strs(a, 2)
	if err != nil {
		return nil, err
	}
	if beforeApply != nil {
		beforeApply(s[0])
	}
	if t.Ctx.Err() != nil {
		return nil, context.Cause(t.Ctx)
	}
	if err := h.c.apply(s[0], s[1]); err != nil {
		return nil, err
	}
	return value.NewHash(map[string]value.Object{"namespace": a[0], "applied": a[1]}), nil
}

// approve asks a person in role to approve summary. Only "y" or "yes"
// approves; anything else, or no answer at all, is a no.
func (h *host) approve(t *runtime.Task, a ...value.Object) (value.Object, error) {
	s, err := strs(a, 2)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(h.prompt, "approve? [%s] %s [y/N] ", s[0], s[1])
	ans, err := h.ans.next(t.Ctx)
	if err != nil {
		return nil, err
	}
	if h.ans.from == nil {
		fmt.Fprintf(h.prompt, "%s (from %s)\n", ans, h.ans.file)
	}
	ok := ans == "y" || ans == "yes"
	return &value.Boolean{Value: ok}, nil
}

// config is one invocation's flags.
type config struct {
	answers, cluster              string
	record, replay, resume, audit string
	fsync                         bool
}

// run runs the runbook and returns the exit code.
func run(cfg config, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := cfg.do(stdin, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func (cfg config) do(stdin io.Reader, stdout, stderr io.Writer) error {
	if cfg.audit != "" {
		return audit(cfg.audit, stdout)
	}
	c, err := loadCluster(cfg.cluster)
	if err != nil {
		return err
	}
	ans := &answers{from: stdin}
	if cfg.answers != "" {
		b, err := os.ReadFile(cfg.answers)
		if err != nil {
			return err
		}
		ans = &answers{lines: strings.Fields(string(b)), file: cfg.answers}
	}
	h := &host{c: c, ans: ans, prompt: stderr}
	opts := arv.Options{Caps: grants, Out: stdout, Effects: h.effects(), Limits: runtime.Limits{Timeout: time.Hour}}
	closeLog, err := cfg.logOptions(&opts)
	if err != nil {
		return err
	}
	defer closeLog()
	if _, err := arv.Run(script, opts); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "cluster: %s\n", c)
	return nil
}

// logOptions sets opts up for -record, -replay or -resume (at most one),
// and returns what closes the log.
func (cfg config) logOptions(opts *arv.Options) (func(), error) {
	n := 0
	for _, f := range []string{cfg.record, cfg.replay, cfg.resume} {
		if f != "" {
			n++
		}
	}
	switch {
	case n > 1:
		return nil, errors.New("-record, -replay and -resume exclude each other")
	case cfg.record != "":
		f, err := os.OpenFile(cfg.record, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, err
		}
		opts.Record = f
		if cfg.fsync {
			opts.RecordSync = f.Sync
		}
		return func() { f.Close() }, nil
	case cfg.replay != "":
		l, err := readLog(cfg.replay)
		if err != nil {
			return nil, err
		}
		opts.Replay, opts.Caps, opts.Limits = l, nil, runtime.Limits{}
		return func() {}, nil
	case cfg.resume != "":
		f, err := os.OpenFile(cfg.resume, os.O_RDWR, 0)
		if err != nil {
			return nil, err
		}
		l, err := runtime.ReadLog(f)
		if err == nil { // drop a partial last line: the resume appends after the whole ones
			if err = f.Truncate(l.Size); err == nil {
				_, err = f.Seek(l.Size, io.SeekStart)
			}
		}
		if err != nil {
			f.Close()
			return nil, err
		}
		opts.Resume, opts.Record, opts.Limits = l, f, runtime.Limits{}
		if cfg.fsync {
			opts.RecordSync = f.Sync
		}
		return func() { f.Close() }, nil
	}
	return func() {}, nil
}

func readLog(path string) (*runtime.Log, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return runtime.ReadLog(f)
}

func main() {
	var cfg config
	flag.StringVar(&cfg.answers, "answers", "", "take approvals from `FILE`, one y or n per line, instead of the terminal")
	flag.StringVar(&cfg.cluster, "cluster", "", "keep the fake cluster in `FILE` (JSON)")
	flag.StringVar(&cfg.record, "record", "", "write the run's effect log to `FILE`")
	flag.StringVar(&cfg.replay, "replay", "", "replay the effect log in `FILE`: nothing is asked or applied")
	flag.StringVar(&cfg.resume, "resume", "", "resume the run whose log is `FILE`, appending to it")
	flag.StringVar(&cfg.audit, "audit", "", "print the approvals and applies in the log `FILE`, with their times")
	flag.BoolVar(&cfg.fsync, "fsync", false, "with -record or -resume: sync the log after every effect")
	flag.Parse()
	os.Exit(run(cfg, os.Stdin, os.Stdout, os.Stderr))
}
