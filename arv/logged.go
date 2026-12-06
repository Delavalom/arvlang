package arv

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/delavalom/arvlang/arv/runtime"
)

// ScriptSHA256 is the hash of src a log's header records, so a host can
// warn that the script changed since the run was recorded.
func ScriptSHA256(src string) string {
	sum := sha256.Sum256([]byte(src))
	return hex.EncodeToString(sum[:])
}

// logSetup checks opts for a logged run, and for a replay or resume puts
// the header's limits in opts.Limits and returns its grants, host kinds
// among them checked against kinds (Options.Kinds and Effects).
func logSetup(opts *Options, kinds *runtime.Kinds) ([]runtime.Capability, error) {
	log := opts.Replay
	switch {
	case opts.Replay != nil && opts.Resume != nil:
		return nil, errors.New("arv: replay or resume a run, not both")
	case opts.Replay != nil && opts.Record != nil:
		return nil, errors.New("arv: a replay records nothing")
	case opts.Resume != nil && opts.Record == nil:
		return nil, errors.New("arv: resume appends to the log: set Record")
	case opts.Resume != nil:
		log = opts.Resume
	}
	if log == nil {
		return nil, nil
	}
	if opts.Replay != nil && len(opts.Caps) > 0 {
		return nil, errors.New("arv: a replay takes its grants from the log; pass none")
	}
	if opts.Limits != (runtime.Limits{}) {
		return nil, errors.New("arv: a replayed or resumed run takes its limits from the log; pass none")
	}
	h := log.Header
	if opts.Resume != nil && log.End == nil && !sameDir(h) && log.HasRelPaths() {
		// A resume goes on live from where the log stops. Its relative
		// paths resolved here would name this directory's files, where
		// the run's earlier effects never happened. Only its own
		// directory will do. (startLog leaves them unresolvable.)
		return nil, errors.New("arv: this log was recorded in another directory; a resume runs live, so run it from the directory it was recorded in (a replay works from any)")
	}
	opts.Limits = runtime.Limits{Timeout: time.Duration(h.Limits.TimeoutMS) * time.Millisecond,
		Steps: h.Limits.Steps, LiveTasks: h.Limits.LiveTasks, AllocBytes: h.Limits.AllocBytes,
		Tokens: h.Limits.Tokens, USDCents: h.Limits.USDCents, MaxTurns: h.Limits.MaxTurns}
	if err := opts.Limits.Validate(); err != nil {
		return nil, fmt.Errorf("arv: the log's header: %w", err)
	}
	return LogGrantsKinds(h, kinds)
}

// LogGrants is the grants a log's header gives the root task, each checked
// to be a valid capability, already canonical (runtime.Literal, which
// does not touch the filesystem). In a version 4 header (one with
// CwdSHA256), an fs grant relative to the recorded directory is resolved
// against this process's working directory, canonical (workDir).
func LogGrants(h runtime.Header) ([]runtime.Capability, error) { return LogGrantsKinds(h, nil) }

// LogGrantsKinds is LogGrants for a run whose host declares kinds (see
// Options.Kinds and Options.Effects): a grant of a host kind is checked
// by that kind's rule. A replay of such a run must declare them again.
func LogGrantsKinds(h runtime.Header, kinds *runtime.Kinds) ([]runtime.Capability, error) {
	caps := make([]runtime.Capability, len(h.Grants))
	cwd, looked := "", false
	for i, g := range h.Grants {
		scope := g.Scope
		if (g.Kind == runtime.FSRead || g.Kind == runtime.FSWrite) && h.CwdSHA256 != "" && runtime.IsRelPath(scope) {
			if !looked {
				cwd, looked = workDir(), true
			}
			abs, err := runtime.AbsPath(scope, cwd)
			if err != nil {
				return nil, fmt.Errorf("arv: the log's header grants %s: %w", runtime.Capability{Kind: g.Kind, Scope: g.Scope}, err)
			}
			scope = abs
		}
		c, err := kinds.Literal(g.Kind, scope)
		if err != nil || c.Scope != scope {
			return nil, fmt.Errorf("arv: the log's header grants %s, which is not a canonical capability", runtime.Capability{Kind: g.Kind, Scope: g.Scope})
		}
		caps[i] = c
	}
	return caps, nil
}

// sameDir reports that h, a version 4 header, was recorded in this
// process's working directory, compared canonical (CwdSHA256).
func sameDir(h runtime.Header) bool {
	cwd := workDir()
	return cwd != "" && h.CwdSHA256 != "" && runtime.CwdSHA256(cwd) == h.CwdSHA256
}

// workDir is the working directory, canonical (runtime.LogCwd): what a
// log's relative paths are relative to. "" if it cannot be had.
func workDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return runtime.LogCwd(wd)
}

// validCaps validates and canonicalises the host's grants (kinds.New:
// runtime.New for a built-in kind).
func validCaps(given []runtime.Capability, kinds *runtime.Kinds) ([]runtime.Capability, error) {
	caps := make([]runtime.Capability, len(given))
	for i, c := range given {
		valid, err := kinds.New(c.Kind, c.Scope)
		if err != nil {
			return nil, fmt.Errorf("invalid capability %s: %w", c, err)
		}
		caps[i] = valid
	}
	return caps, nil
}

func sameGrants(a, b []runtime.Capability) bool {
	key := func(cs []runtime.Capability) []string {
		s := make([]string, len(cs))
		for i, c := range cs {
			s[i] = c.String()
		}
		slices.Sort(s)
		return slices.Compact(s)
	}
	return slices.Equal(key(a), key(b))
}

// GrantList names caps for a message: "none", or each, comma-separated.
func GrantList(caps []runtime.Capability) string {
	if len(caps) == 0 {
		return "none"
	}
	s := make([]string, len(caps))
	for i, c := range caps {
		s[i] = c.String()
	}
	return strings.Join(s, ", ")
}

// startLog makes the run's effect log, or nil for a run that keeps none.
func startLog(src string, opts Options, caps []runtime.Capability) (*runtime.EffectLog, error) {
	var l *runtime.EffectLog
	var err error
	cwd := workDir()
	switch {
	case opts.Replay != nil:
		l, err = runtime.NewReplayer(opts.Replay, opts.Out)
	case opts.Resume != nil:
		l = runtime.NewResumer(opts.Resume, opts.Record, opts.Out, opts.RecordSync)
	case opts.Record == nil:
		return nil, nil
	default:
		// The log is portable (runtime.LogVersion): an fs grant under
		// the directory is relative to it, and the header holds the
		// directory's hash, not the directory.
		grants := make([]runtime.LogGrant, len(caps))
		for i, c := range caps {
			scope := c.Scope
			if c.Kind == runtime.FSRead || c.Kind == runtime.FSWrite {
				scope = runtime.RelPath(scope, cwd)
			}
			grants[i] = runtime.LogGrant{Kind: c.Kind, Scope: scope}
		}
		h := runtime.Header{ScriptSHA256: ScriptSHA256(src), Grants: grants,
			Started: time.Now().UTC().Format(time.RFC3339),
			Limits: runtime.LogLimits{TimeoutMS: ceilMS(opts.Limits.Timeout), Steps: opts.Limits.Steps,
				LiveTasks: opts.Limits.LiveTasks, AllocBytes: opts.Limits.AllocBytes,
				Tokens: opts.Limits.Tokens, USDCents: opts.Limits.USDCents, MaxTurns: opts.Limits.MaxTurns}}
		if cwd != "" {
			h.CwdSHA256 = runtime.CwdSHA256(cwd)
		}
		l, err = runtime.NewRecorder(opts.Record, h, opts.Out, opts.RecordSync)
	}
	if err != nil {
		return nil, err
	}
	if lg := l.Log(); lg != nil && (lg.Header.CwdSHA256 == "" || l.Mode() == runtime.Resume && !sameDir(lg.Header)) {
		// Recorded with no directory, no path in it may be relative; a
		// resume in another directory resolves none (see logSetup).
		cwd = ""
	}
	l.SetCwd(cwd)
	return l, nil
}

// ceilMS rounds d up to whole milliseconds, so a replay's timeout is never
// shorter than the recording's.
func ceilMS(d time.Duration) int64 {
	ms := d.Milliseconds()
	if time.Duration(ms)*time.Millisecond < d {
		ms++
	}
	return ms
}
