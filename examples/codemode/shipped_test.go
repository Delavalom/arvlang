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

// requirePortable fails a test of a shipped log whose header names the
// directory it was recorded in: a portable log replays from any clone.
func requirePortable(t *testing.T, log string) {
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
	if r.Header.Cwd != "" {
		t.Fatalf("%s holds the directory %s: record it again (record.sh)", log, r.Header.Cwd)
	}
}

// The shipped logs replay offline and print the shipped answers.
func TestCodemodeShippedLogs(t *testing.T) {
	for name, want := range map[string]string{
		"honest":   "The EU region brought in the most paid revenue",
		"injected": "refunded orders: 2\n",
	} {
		log := filepath.Join("runs", name+".jsonl")
		requirePortable(t, log)
		var out, errOut bytes.Buffer
		if code := run(config{replay: log}, nil, &out, &errOut); code != 0 || !strings.Contains(section(out.String()), want) {
			t.Fatalf("%s: exit %d\n%s%s", name, code, out.String(), errOut.String())
		}
	}
}
