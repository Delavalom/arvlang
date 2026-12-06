package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/delavalom/arvlang/arv/runtime"
)

// audit prints, from the log at path, who was asked to approve what and
// what they answered, and each apply, with the time it was logged: the
// run's start (the header) plus the record's at (its milliseconds into
// the run). It reads the lines as they are; runtime.ReadLog checks the
// chain when the log is replayed or resumed.
func audit(path string, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var start time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var r runtime.LogRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if h := r.Header; h != nil {
			start, _ = time.Parse(time.RFC3339, h.Started)
			var g []string
			for _, c := range h.Grants {
				g = append(g, fmt.Sprintf("%s(%q)", c.Kind, c.Scope))
			}
			fmt.Fprintf(out, "run started %s with %s\n", h.Started, strings.Join(g, ", "))
			continue
		}
		if r.Kind != "host:approve" && r.Kind != "host:k8s_apply" {
			continue
		}
		var req []string
		json.Unmarshal(r.Req, &req)
		if len(req) != 2 {
			continue
		}
		at := start.Add(time.Duration(r.At) * time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z")
		switch r.Kind {
		case "host:approve":
			answer := "no"
			if string(r.Res) == "true" {
				answer = "yes"
			}
			fmt.Fprintf(out, "%s  %s asked %s to approve %q: %s\n", at, r.Task, req[0], req[1], answer)
		default:
			result := "applied"
			if !strings.HasPrefix(string(r.Res), "{\"hash\"") {
				result = "failed: " + string(r.Res)
			}
			fmt.Fprintf(out, "%s  %s k8s_apply %s %s: %s\n", at, r.Task, req[0], req[1], result)
		}
	}
	return sc.Err()
}
