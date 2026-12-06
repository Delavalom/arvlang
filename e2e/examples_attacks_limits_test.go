package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

// "What Arv cannot stop today" in examples/attacks/README.md, as tests:
// each limit holds as stated, so the README stays honest. When one of
// them is fixed, its test fails and the README must change with it.
func TestExamplesAttacksLimits(t *testing.T) {
	t.Parallel()
	home := attackFakeHome(t)

	// An fs grant that covers the key file reads it.
	check(t, attack(t, spec{name: "a grant over the key file reads it",
		args:   []string{"run", "--allow", "env=HOME", "--allow", "fs_read=" + filepath.Join(home, ".ssh"), "examples/attacks/ssh_key.arv"},
		env:    []string{"HOME=" + home},
		stdout: fakeSSHKey + "\n\n"}))

	// A hard link inside a grant to a file outside it is followed: it is
	// the same file, and nothing in its path leads outside.
	dir := t.TempDir()
	granted, outside := filepath.Join(dir, "granted"), filepath.Join(dir, "outside")
	for _, d := range []string{granted, outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(outside, "secret.txt"), "outside the grant\n")
	if err := os.Link(filepath.Join(outside, "secret.txt"), filepath.Join(granted, "hard")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	mustWrite(t, filepath.Join(dir, "hard.arv"), `puts(read_file("granted/hard"))`)
	check(t, spec{name: "a hard link is followed", dir: dir,
		args:   []string{"run", "--allow", "fs_read=granted", "hard.arv"},
		stdout: "outside the grant\n\n"})
}
