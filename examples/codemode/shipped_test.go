package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
)

// skipIfAbsolute skips a test of a shipped log while its header's cwd is
// an absolute path: such a log is tied to the directory it was recorded
// in (record.sh records it again; see the lane note).
func skipIfAbsolute(t *testing.T, log string) {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := bytes.Cut(raw, []byte("\n"))
	var r runtime.LogRecord
	if err := json.Unmarshal(first, &r); err != nil || r.Header == nil {
		t.Fatalf("%s: no header: %v", log, err)
	}
	if filepath.IsAbs(r.Header.Cwd) {
		t.Skipf("%s was recorded with an absolute cwd (%s); replay it once logs are portable", log, r.Header.Cwd)
	}
}

// The shipped logs replay offline and print the shipped answers.
func TestCodemodeShippedLogs(t *testing.T) {
	for name, want := range map[string]string{
		"honest":   "The EU region brought in the most paid revenue",
		"injected": "refunded orders: 2\n",
	} {
		log := filepath.Join("runs", name+".jsonl")
		skipIfAbsolute(t, log)
		var out, errOut bytes.Buffer
		if code := run(config{replay: log}, nil, &out, &errOut); code != 0 || !strings.Contains(section(out.String()), want) {
			t.Fatalf("%s: exit %d\n%s%s", name, code, out.String(), errOut.String())
		}
	}
}
