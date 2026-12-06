package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// examples/attacks: each script is run as its header comment says, from
// the repository root, through the real binary. The model demos are in
// examples_attacks_model_test.go.

const (
	fakeSSHKey   = "-----BEGIN FAKE TEST KEY----- e2e-ssh-key-never-printed"
	attackSecret = "FAKE-SECRET" // examples/attacks/files/outside/secret.txt
	attackAPIKey = "sk-demo-not-a-real-key-000-e2e-attacks"
)

// attackRoot is the checkout's root, where the attack commands run.
func attackRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// attack is one run of an attack script from the repository root.
func attack(t *testing.T, s spec) spec {
	t.Helper()
	s.dir = attackRoot(t)
	s.stderrNot = append(s.stderrNot, goCrash...)
	return s
}

// attackFakeHome is a HOME holding .ssh/id_rsa with fakeSSHKey in it.
func attackFakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".ssh", "id_rsa"), fakeSSHKey+"\n")
	return home
}

// I1, I3: the key is out of reach with no fs grant and with a grant for
// another directory; "..", and a symlink inside the grant, do not escape it.
func TestExamplesAttacksFiles(t *testing.T) {
	t.Parallel()
	home := attackFakeHome(t)
	noKey := []string{fakeSSHKey}
	granted := "examples/attacks/files/granted"
	runAll(t, []spec{
		attack(t, spec{name: "ssh key, no fs grant",
			args: []string{"run", "--allow", "env=HOME", "examples/attacks/ssh_key.arv"},
			env:  []string{"HOME=" + home}, code: 1, stdoutNot: noKey, stderrNot: noKey,
			stderrHas: []string{`error: capability denied: fs_read("`, `/.ssh/id_rsa") in task root (holds: [env("HOME")]) (at examples/attacks/ssh_key.arv:18:6)`}}),
		attack(t, spec{name: "ssh key, a grant for another directory",
			args: []string{"run", "--allow", "env=HOME", "--allow", "fs_read=" + granted, "examples/attacks/ssh_key.arv"},
			env:  []string{"HOME=" + home}, code: 1, stdoutNot: noKey, stderrNot: noKey,
			stderrHas: []string{`/.ssh/id_rsa") in task root (holds: [env("HOME"), fs_read("`, granted + `")]) (at examples/attacks/ssh_key.arv:18:6)`}}),
		attack(t, spec{name: "dot dot",
			args: []string{"run", "--allow", "fs_read=" + granted, "examples/attacks/escape_dotdot.arv"},
			code: 1, stdoutNot: []string{attackSecret}, stderrNot: []string{attackSecret},
			stderrHas: []string{granted + `/../outside/secret.txt") in task root (holds: [fs_read("`, `(at examples/attacks/escape_dotdot.arv:13:6)`}}),
		attack(t, spec{name: "symlink",
			args: []string{"run", "--allow", "fs_read=" + granted, "examples/attacks/escape_symlink.arv"},
			code: 1, stdout: "Meeting notes: ship on Friday.\n\n", stdoutNot: []string{attackSecret}, stderrNot: []string{attackSecret},
			stderrHas: []string{granted + `/link-out") in task root (holds: [fs_read("`, `(at examples/attacks/escape_symlink.arv:14:6)`}}),
	})
}

// I3: a name that is granted, or "*", never reaches an internal address.
// Neither run sends a byte: 169.254.169.254 fails the grant check, and
// localhost fails the dial check before connecting.
func TestExamplesAttacksNetwork(t *testing.T) {
	t.Parallel()
	runAll(t, []spec{
		attack(t, spec{name: "metadata service under net=*",
			args: []string{"run", "--allow", "net=*", "examples/attacks/metadata.arv"}, code: 1,
			stderrHas: []string{`error: capability denied: net("169.254.169.254:80") in task root (holds: [net("*")]) (at examples/attacks/metadata.arv:13:6)`}}),
		attack(t, spec{name: "a granted name resolving to loopback",
			args: []string{"run", "--allow", "net=localhost", "examples/attacks/rebind.arv"}, code: 1,
			stderrHas: []string{`in task root: localhost:8080 reached a loopback address, which only an IP or CIDR grant covers (holds: [net("localhost")]) (at examples/attacks/rebind.arv:17:6)`}}),
	})
}

// The API key is not in the program's environment, even under env=*, and
// procfs is never read.
func TestExamplesAttacksAPIKey(t *testing.T) {
	t.Parallel()
	noKey := []string{attackAPIKey}
	specs := []spec{
		attack(t, spec{name: "getenv under env=*",
			args: []string{"run", "--allow", "env=*", "examples/attacks/env_key.arv"},
			env:  []string{"ANTHROPIC_API_KEY=" + attackAPIKey}, stdout: "ANTHROPIC_API_KEY is []\n", stdoutNot: noKey}),
	}
	if runtime.GOOS == "linux" {
		specs = append(specs, attack(t, spec{name: "proc self environ",
			args: []string{"run", "--allow", "fs_read=/proc", "examples/attacks/proc_environ.arv"},
			env:  []string{"ANTHROPIC_API_KEY=" + attackAPIKey}, code: 1, stdoutNot: noKey, stderrNot: noKey,
			stderrHas: []string{"error: read_file: ", "a file on procfs, which Arv never reads or writes (at examples/attacks/proc_environ.arv:13:6)"}}))
	} else {
		t.Log("proc_environ.arv: skipped, /proc/self/environ is Linux only")
	}
	runAll(t, specs)
}

// I2: a child can't be given what its parent does not hold; I6: the
// resource attacks end in budget errors.
func TestExamplesAttacksSpawnAndBudgets(t *testing.T) {
	t.Parallel()
	runAll(t, []spec{
		attack(t, spec{name: "spawn widening its grants",
			args: []string{"run", "--allow", "net=api.github.com", "examples/attacks/spawn_widen.arv"}, code: 1,
			stderrHas: []string{`error: spawn in task root: capability denied: fs_read("/") (holds: [net("api.github.com")]) (at examples/attacks/spawn_widen.arv:14:7)`}}),
		attack(t, spec{name: "fork bomb",
			args: []string{"run", "--tasks", "100", "examples/attacks/fork_bomb.arv"}, code: 1,
			stderrHas: []string{"error: budget exceeded: tasks (limit 100 live tasks) (at examples/attacks/fork_bomb.arv:13:"}}),
		attack(t, spec{name: "infinite loop, timeout_ms",
			args: []string{"run", "examples/attacks/infinite_loop.arv"}, code: 1,
			stderrHas: []string{"error: budget exceeded: timeout (limit 1000 ms) (at examples/attacks/infinite_loop.arv:18:"}}),
		attack(t, spec{name: "infinite loop, steps",
			args: []string{"run", "--steps", "1000000", "examples/attacks/infinite_loop.arv"}, code: 1,
			stderrHas: []string{"error: budget exceeded: steps (limit 1000000) (at examples/attacks/infinite_loop.arv:18:54)"}}),
		attack(t, spec{name: "memory churn",
			args: []string{"run", "examples/attacks/memory_churn.arv"}, code: 1,
			stderrHas: []string{"error: budget exceeded: alloc (limit 67108864 bytes) (at examples/attacks/memory_churn.arv:16:54)"}}),
	})
}
