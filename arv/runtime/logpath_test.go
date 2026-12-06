package runtime

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A path under the recorded directory is stored relative to it, and only
// such a path: the directory itself, a sibling with a shared prefix and
// anything outside stay as they are. I7: the log names the same effect
// from any directory.
func TestRelPath(t *testing.T) {
	for _, tt := range []struct{ p, base, want string }{
		{"/a/b", "/a/b", "."},
		{"/a/b/c", "/a/b", "./c"},
		{"/a/b/c/d.txt", "/a/b", "./c/d.txt"},
		{"/a/bc", "/a/b", "/a/bc"},     // a sibling sharing the prefix
		{"/a/bc/d", "/a/b", "/a/bc/d"}, // below that sibling
		{"/a", "/a/b", "/a"},           // the parent
		{"/x/y", "/a/b", "/x/y"},
		{"/a/b/c", "", "/a/b/c"},    // no directory: nothing mapped
		{"/a/b/c", "a/b", "/a/b/c"}, // a relative base maps nothing
		{"/", "/", "."},             // the cwd is the root
		{"/etc/hosts", "/", "./etc/hosts"},
	} {
		if got := RelPath(tt.p, tt.base); got != tt.want {
			t.Errorf("RelPath(%q, %q) = %q, want %q", tt.p, tt.base, got, tt.want)
		}
	}
}

// AbsPath undoes RelPath against any base, and refuses a relative form
// RelPath never writes: one that climbs out with "..", or is not clean,
// so a forged log cannot name a path outside the directory as inside it.
func TestAbsPath(t *testing.T) {
	for _, tt := range []struct{ p, base, want string }{
		{".", "/b", "/b"},
		{"./c", "/b", "/b/c"},
		{"./c/d.txt", "/x/y", "/x/y/c/d.txt"},
		{"/abs/path", "/b", "/abs/path"},
		{"/abs/path", "", "/abs/path"},
		{"./etc", "/", "/etc"},
		{".", "/", "/"},
	} {
		got, err := AbsPath(tt.p, tt.base)
		if err != nil || got != tt.want {
			t.Errorf("AbsPath(%q, %q) = %q, %v, want %q", tt.p, tt.base, got, err, tt.want)
		}
	}
	for _, p := range []string{"./..", "./../x", "./a/../..", "./a/../b", "./a/./b", "./a//b", "./a/", "./.", "./", "..", "c", "", ".x"} {
		if got, err := AbsPath(p, "/b"); err == nil {
			t.Errorf("AbsPath(%q) = %q, want an error", p, got)
		}
	}
	if _, err := AbsPath("./c", ""); err != ErrNoBase {
		t.Errorf("AbsPath with no base: %v, want ErrNoBase", err)
	}
	for _, base := range []string{"/a/b", "/", "/a/b c/d"} {
		for _, p := range []string{base, base + "/x", base + "/x/y.txt", "/elsewhere/z"} {
			p = filepath.Clean(p)
			back, err := AbsPath(RelPath(p, base), base)
			if err != nil || back != p {
				t.Errorf("round trip of %q under %q: %q, %v", p, base, back, err)
			}
		}
	}
}

// The directory is canonical, so a cwd reached through a symlink (macOS
// /tmp is /private/tmp) maps the same canonical paths as its target.
func TestLogCwdFollowsSymlinks(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks:", err)
	}
	canon := LogCwd(real)
	if canon == "" || LogCwd(link) != canon {
		t.Fatalf("LogCwd(%q) = %q, LogCwd(%q) = %q", real, canon, link, LogCwd(link))
	}
	file, err := Canonical(filepath.Join(link, "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := RelPath(file, LogCwd(link)); got != "./f.txt" {
		t.Fatalf("RelPath(%q) through the link = %q", file, got)
	}
	if CwdSHA256(LogCwd(link)) != CwdSHA256(canon) || CwdSHA256(canon) == CwdSHA256(canon+"x") {
		t.Fatal("the hash does not follow the canonical directory")
	}
	if LogCwd("") != "" || LogCwd("relative") != "" {
		t.Fatal("LogCwd of no directory, or a relative one, should be empty")
	}
}

// A version 3 log still reads, and keeps its absolute paths; a header of
// either version naming its directory the other version's way is refused.
func TestReadLogVersions(t *testing.T) {
	read := func(v int, h Header) (*Log, error) {
		var buf bytes.Buffer
		w := &logWriter{w: &buf}
		for _, r := range []*LogRecord{{V: v, Header: &h}, {End: &End{Result: []byte(`[null]`)}}} {
			if err := w.append(r); err != nil {
				t.Fatal(err)
			}
		}
		return ReadLog(&buf)
	}
	l, err := read(3, Header{Cwd: "/rec"})
	if err != nil || l.Version != 3 || l.Header.Cwd != "/rec" {
		t.Fatalf("a version 3 log: %v, %+v", err, l)
	}
	if rl, _ := NewReplayer(l, &bytes.Buffer{}); rl.Portable() {
		t.Fatal("a version 3 log replays as portable")
	} else if p, err := rl.AbsPath("./x"); err != nil || p != "./x" {
		t.Fatalf("a version 3 log resolved %q, %v", p, err)
	}
	l, err = read(4, Header{CwdSHA256: CwdSHA256("/rec")})
	if err != nil || l.Version != 4 {
		t.Fatalf("a version 4 log: %v", err)
	}
	if rl, _ := NewReplayer(l, &bytes.Buffer{}); !rl.Portable() {
		t.Fatal("a version 4 log replays as not portable")
	}
	for _, bad := range []struct {
		v int
		h Header
	}{{3, Header{CwdSHA256: "ab"}}, {4, Header{Cwd: "/rec"}}, {5, Header{}}} {
		if _, err := read(bad.v, bad.h); err == nil || !strings.Contains(err.Error(), "header") {
			t.Errorf("version %d header %+v: %v", bad.v, bad.h, err)
		}
	}
}

// FuzzAbsPath: a relative path AbsPath accepts resolves to a clean path
// at or below the directory, and RelPath gives it back; it never panics.
func FuzzAbsPath(f *testing.F) {
	for _, p := range []string{".", "./a", "./a/b", "./../x", "./a/../b", "/abs", "a", "./"} {
		f.Add(p, "/base/dir")
	}
	f.Add("./x", "/")
	f.Fuzz(func(t *testing.T, p, base string) {
		got, err := AbsPath(p, base)
		if err != nil || filepath.IsAbs(p) {
			return
		}
		if filepath.Clean(got) != got || (got != base && !strings.HasPrefix(got, strings.TrimSuffix(base, "/")+"/")) {
			t.Fatalf("AbsPath(%q, %q) = %q: not clean, or not under the base", p, base, got)
		}
		if RelPath(got, base) != p {
			t.Fatalf("RelPath(AbsPath(%q, %q)) = %q", p, base, RelPath(got, base))
		}
	})
}
