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

// The shipped audit trail reads as the README shows it.
func TestRunbookShippedAudit(t *testing.T) {
	code, out, errOut := runIn(config{audit: "audit.jsonl"}, "")
	if code != 0 || strings.Count(out, "asked ops to approve") != 2 || !strings.Contains(out, "prod (web.yaml@v1 -> web.yaml@v2)\": no\n") {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
}

// The shipped log replays: same lines, nothing asked, nothing applied.
// It is skipped while the log's header holds an absolute cwd (record.sh
// records it again once logs are portable).
func TestRunbookShippedLogReplays(t *testing.T) {
	raw, err := os.ReadFile("audit.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := bytes.Cut(raw, []byte("\n"))
	var r runtime.LogRecord
	if err := json.Unmarshal(first, &r); err != nil || r.Header == nil {
		t.Fatalf("no header: %v", err)
	}
	if filepath.IsAbs(r.Header.Cwd) {
		t.Skipf("audit.jsonl was recorded with an absolute cwd (%s)", r.Header.Cwd)
	}
	code, out, errOut := runIn(config{replay: "audit.jsonl"}, "")
	if code != 0 || !strings.Contains(out, "stopped: ops said no to prod") || errOut != "" {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
}
