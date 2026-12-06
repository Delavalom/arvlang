package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// A version 4 effect log is portable: a canonical path under the
// directory the run was recorded in is stored relative to it, so the log
// replays from any clone, and holds no absolute path of the recording
// machine for those paths. The relative form starts with "." ("." for the
// directory itself, "./" and the rest below it), so it is never taken
// for an absolute path; a path outside the directory stays absolute.
// The header holds a hash of the directory (Header.CwdSHA256), not the
// directory: a resume, which runs live, checks it (LogCwd).
//
// Paths in the log that get this form: the header's fs grants, and the
// canonical grants a spawn's record gives the child. A spawn's request
// names an fs capability as the program wrote it (see value.Capability).

// RelPath is p, a canonical absolute path, as a version 4 log stores it
// for a run recorded in base, a canonical directory: relative to base if
// it is base or lies below it, else p as it is. A base that is empty,
// relative or not clean maps nothing.
func RelPath(p, base string) string {
	if !cleanAbs(base) {
		return p
	}
	if p == base {
		return "."
	}
	rest, ok := below(p, base)
	if !ok {
		return p
	}
	return "./" + rest
}

// cleanAbs reports that dir is absolute and clean, as a canonical
// directory is: anything else is no directory to map against.
func cleanAbs(dir string) bool { return filepath.IsAbs(dir) && filepath.Clean(dir) == dir }

// below is p's part after base and one separator, if p lies below base.
func below(p, base string) (string, bool) {
	if base == string(filepath.Separator) {
		if len(p) > 1 && p[0] == filepath.Separator {
			return p[1:], true
		}
		return "", false
	}
	n := len(base)
	if len(p) > n+1 && p[n] == filepath.Separator && p[:n] == base {
		return p[n+1:], true
	}
	return "", false
}

// IsRelPath reports that p is in RelPath's relative form.
func IsRelPath(p string) bool { return p == "." || strings.HasPrefix(p, "./") }

// ErrNoBase is AbsPath's error for a relative path when the directory to
// resolve it against is not known.
var ErrNoBase = errors.New("the log names a path relative to the directory it was recorded in, and this run cannot resolve it (a resume must run in that directory)")

// AbsPath is RelPath's inverse: p resolved against base, the canonical
// directory of the run reading the log. An absolute p is returned as it
// is. A relative one must be what RelPath writes for a canonical path:
// "." or "./" and a clean local path ("..", "." and empty components are
// refused), so the result is clean and lies at or below base. Anything
// else is an error.
func AbsPath(p, base string) (string, error) {
	if filepath.IsAbs(p) {
		return p, nil
	}
	if !IsRelPath(p) {
		return "", fmt.Errorf("path %q is neither absolute nor relative to the recorded directory", p)
	}
	if !cleanAbs(base) {
		return "", ErrNoBase
	}
	if p == "." {
		return base, nil
	}
	rest := p[2:]
	if rest == "." || !filepath.IsLocal(rest) || filepath.Clean(rest) != rest {
		return "", fmt.Errorf("path %q is not a clean path below the recorded directory", p)
	}
	if base == string(filepath.Separator) {
		return base + rest, nil
	}
	return base + string(filepath.Separator) + rest, nil
}

// CwdSHA256 is the hash a version 4 header holds for dir, the canonical
// directory a run was recorded in: hex SHA-256 of its bytes. It says
// whether a later run is in the same directory without naming it; it
// hides nothing from someone who can guess the path.
func CwdSHA256(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(sum[:])
}

// LogCwd is the directory a run resolves a log's relative paths against:
// the working directory wd, canonical (symlinks followed, so /tmp and
// /private/tmp on macOS are one directory), or "" if it cannot be
// canonicalised.
func LogCwd(wd string) string {
	if wd == "" {
		return ""
	}
	c, err := Canonical(wd)
	if err != nil {
		return ""
	}
	return c
}

// HasRelPaths reports that the log holds a path relative to the directory
// it was recorded in: an fs grant in its header, or in what a spawn's
// record gives the child. A resume, which goes on live, may then run only
// in that directory (arv.Run checks): the paths would name another
// directory's files, where the run's earlier effects never happened. A
// version 3 log has none. A scope the log writes as a reference or as
// bytes (value.Encode) is not looked at here; the spawn's replay refuses
// such a relative one if it cannot be resolved (EffectLog.AbsPath).
func (l *Log) HasRelPaths() bool {
	if l.Version < 4 {
		return false
	}
	for _, g := range l.Header.Grants {
		if (g.Kind == FSRead || g.Kind == FSWrite) && IsRelPath(g.Scope) {
			return true
		}
	}
	for _, recs := range l.tasks {
		for i := range recs {
			if recs[i].Kind == "spawn" && recs[i].Check == 0 && relGrants(recs[i].Res) {
				return true
			}
		}
	}
	return false
}

// relGrants reports that res, a spawn's logged result (a list of
// [kind, scope] pairs, or an error), names a relative fs scope.
func relGrants(res json.RawMessage) bool {
	var pairs [][]json.RawMessage
	if json.Unmarshal(res, &pairs) != nil {
		return false
	}
	for _, p := range pairs {
		var kind, scope string
		if len(p) == 2 && json.Unmarshal(p[0], &kind) == nil && json.Unmarshal(p[1], &scope) == nil &&
			(Kind(kind) == FSRead || Kind(kind) == FSWrite) && IsRelPath(scope) {
			return true
		}
	}
	return false
}
