package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// childEnv, when set, makes the test binary run the runbook host with the
// config it holds (JSON), hanging in k8s_apply for prod, so a test can
// kill it there.
const childEnv = "RUNBOOK_TEST_CHILD"

func TestMain(m *testing.M) {
	if raw := os.Getenv(childEnv); raw != "" {
		var c struct{ Answers, Cluster, Record string }
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			panic(err)
		}
		beforeApply = func(ns string) {
			if ns == "prod" {
				fmt.Fprintln(os.Stderr, "HANGING before the prod apply")
				select {} // until the test kills the process
			}
		}
		os.Exit(run(config{answers: c.Answers, cluster: c.Cluster, record: c.Record, fsync: true}, os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// SIGKILL after ops approved prod and before the prod apply, then
// -resume: the resume asks nobody (its answers file says no to all, so a
// second asking would stop prod), applies staging no second time, and
// applies prod once. The resumed log's audit shows both approvals.
func TestRunbookResumeAfterKillAsksNoOneAgain(t *testing.T) {
	dir := t.TempDir()
	log, cluster := filepath.Join(dir, "run.jsonl"), filepath.Join(dir, "cluster.json")
	cfg, _ := json.Marshal(map[string]string{"Answers": "answers-yes.txt", "Cluster": cluster, "Record": log})
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), childEnv+"="+string(cfg))
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	hung := make(chan string, 1)
	go func() {
		var seen strings.Builder
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			seen.WriteString(sc.Text())
			seen.WriteByte('\n')
			if strings.HasPrefix(sc.Text(), "HANGING") {
				hung <- seen.String()
				return
			}
		}
		if err := sc.Err(); err != nil {
			seen.WriteString(err.Error())
		}
		hung <- seen.String()
	}()
	select {
	case s := <-hung:
		if !strings.Contains(s, "HANGING") {
			cmd.Wait()
			t.Fatalf("the child ended before the prod apply:\n%s", s)
		}
	case <-time.After(5 * time.Minute):
		t.Fatal("the child never reached the prod apply")
	}
	cmd.Process.Kill()
	cmd.Wait()

	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if a, k := strings.Count(string(raw), `"kind":"host:approve"`), strings.Count(string(raw), `"kind":"host:k8s_apply"`); a != 2 || k != 1 || strings.Contains(string(raw), `"end"`) {
		t.Fatalf("the killed run's log: %d approvals, %d applies, ended %v", a, k, strings.Contains(string(raw), `"end"`))
	}
	if c, _ := loadCluster(cluster); c.String() != "prod=[web.yaml@v1] staging=[web.yaml@v1 web.yaml@v2]" {
		t.Fatalf("cluster after the kill: %s", c)
	}

	noes := write(t, "no.txt", "n\nn\n")
	code, out, errOut := runIn(config{resume: log, cluster: cluster, answers: noes}, "")
	if code != 0 || !strings.HasSuffix(out, "applied prod: web.yaml@v2\n"+bothApplied) {
		t.Fatalf("resume: exit %d\nstdout %s\nstderr %s", code, out, errOut)
	}
	if strings.Contains(errOut, "approve?") {
		t.Fatalf("the resume asked again:\n%s", errOut)
	}
	code, audit, _ := runIn(config{audit: log}, "")
	if code != 0 || strings.Count(audit, ": yes\n") != 2 || strings.Count(audit, ": applied\n") != 2 {
		t.Fatalf("audit of the resumed log:\n%s", audit)
	}
}
