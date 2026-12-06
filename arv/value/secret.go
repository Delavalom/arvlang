package value

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
)

// SECRET_VAL is the type of a secret (Phase 10).
const SECRET_VAL = "SECRET"

// Secret is text a program marked as secret: secret_env(name) or
// secret(s), and what + makes of one and a string. No builtin turns it into
// text, compares it or measures it: it is not a String, so every string
// builtin refuses it by type. Only an http request header sends its text.
// The effect log never holds the text, only a SHA-256 digest (Digest).
//
// A secret is a list of parts: plain strings and atoms. An atom is one
// secret value with its SHA-256 and, when this run knows it, its text. A
// replay knows only the hash of what secret_env returned, so + must not need
// the text: it joins the lists. The parts are never empty, an atom is
// always among them, and no two plain parts are next to each other.
//
// A Secret is immutable.
type Secret struct {
	parts []secretPart
}

type secretPart struct {
	plain string
	atom  *secretAtom // nil: the part is plain
}

type secretAtom struct {
	sum   [sha256.Size]byte
	text  string
	known bool
}

// SecretPartSize is what one part of a secret costs alloc_mb: the part
// and, for an atom, its hash. An atom's text is charged where it is made
// (secret_env, or the string secret(s) wraps).
const SecretPartSize = 64

// ErrSecret is the error for a value that holds a secret where its text
// would be shown, compared or sent anywhere but a request header.
var ErrSecret = errors.New("a secret cannot be shown, compared or turned into text")

// NewSecret is text as a secret whose text this run knows.
func NewSecret(text string) *Secret {
	return &Secret{parts: []secretPart{{atom: &secretAtom{sum: sha256.Sum256([]byte(text)), text: text, known: true}}}}
}

// SecretOfSum is a secret whose text this run does not know, only its
// SHA-256: what a replay reads back from the log.
func SecretOfSum(sum [sha256.Size]byte) *Secret {
	return &Secret{parts: []secretPart{{atom: &secretAtom{sum: sum}}}}
}

func (s *Secret) Type() ObjectType { return SECRET_VAL }

// Inspect never shows the text.
func (s *Secret) Inspect() string { return "<secret>" }

// Parts is how many parts s has.
func (s *Secret) Parts() int { return len(s.parts) }

// Atom reports whether s is one secret value with nothing joined to it.
func (s *Secret) Atom() bool { return len(s.parts) == 1 }

// Digest is what the log stores for s. For an atom it is the SHA-256 of
// its text. For a secret + joined, it is the SHA-256 of its parts, each
// plain part as its bytes and each atom as its hash, framed so that no
// two different lists of parts give the same input. A replay, which knows
// only the atoms' hashes, computes the same digest.
func (s *Secret) Digest() [sha256.Size]byte {
	if s.Atom() {
		return s.parts[0].atom.sum
	}
	h := sha256.New()
	h.Write([]byte("arv-secret-v1"))
	var n [8]byte
	for _, p := range s.parts {
		if p.atom != nil {
			h.Write([]byte{'h'})
			h.Write(p.atom.sum[:])
			continue
		}
		h.Write([]byte{'p'})
		binary.BigEndian.PutUint64(n[:], uint64(len(p.plain)))
		h.Write(n[:])
		h.Write([]byte(p.plain))
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return sum
}

// DigestText is Digest as the log writes it: "sha256:" and 64 hex digits.
func (s *Secret) DigestText() string {
	d := s.Digest()
	return "sha256:" + hex.EncodeToString(d[:])
}

// ParseDigest reads what DigestText writes: "sha256:" and exactly 64
// lowercase hex digits.
func ParseDigest(text string) ([sha256.Size]byte, bool) {
	var sum [sha256.Size]byte
	h, ok := strings.CutPrefix(text, "sha256:")
	if !ok || len(h) != 2*sha256.Size || strings.ToLower(h) != h {
		return sum, false
	}
	if _, err := hex.Decode(sum[:], []byte(h)); err != nil {
		return sum, false
	}
	return sum, true
}

// Reveal is s's text, and whether this run knows it: it does not for a
// secret a replay read from the log. Only the http sink may call it.
func (s *Secret) Reveal() (string, bool) {
	if s.Atom() {
		a := s.parts[0].atom
		return a.text, a.known
	}
	var b strings.Builder
	for _, p := range s.parts {
		if p.atom == nil {
			b.WriteString(p.plain)
			continue
		}
		if !p.atom.known {
			return "", false
		}
		b.WriteString(p.atom.text)
	}
	return b.String(), true
}

// secretParts is o's parts if o is a secret, or o as one plain part if it
// is a string.
func secretParts(o Object) ([]secretPart, bool) {
	switch o := o.(type) {
	case *Secret:
		return o.parts, true
	case *String:
		if o.Value == "" {
			return nil, true
		}
		return []secretPart{{plain: o.Value}}, true
	}
	return nil, false
}

// JoinSecretCost is what left + right costs when one is a secret and the
// other a string or a secret: SecretPartSize per part of the result and the
// bytes of every plain part in it. ok is false unless that is the case.
func JoinSecretCost(left, right Object) (n int64, ok bool) {
	if left.Type() != SECRET_VAL && right.Type() != SECRET_VAL {
		return 0, false
	}
	l, ok1 := secretParts(left)
	r, ok2 := secretParts(right)
	if !ok1 || !ok2 {
		return 0, false
	}
	parts := len(l) + len(r)
	if len(l) > 0 && len(r) > 0 && l[len(l)-1].atom == nil && r[0].atom == nil {
		parts-- // the two plain parts become one
	}
	n = SecretPartSize * int64(parts)
	for _, p := range [][]secretPart{l, r} {
		for _, q := range p {
			n += int64(len(q.plain))
		}
	}
	return n, true
}

// JoinSecret is left + right when one is a secret and the other a string
// or a secret (JoinSecretCost says which); nil otherwise.
func JoinSecret(left, right Object) *Secret {
	if _, ok := JoinSecretCost(left, right); !ok {
		return nil
	}
	l, _ := secretParts(left)
	r, _ := secretParts(right)
	parts := make([]secretPart, 0, len(l)+len(r))
	parts = append(parts, l...)
	for _, p := range r {
		if last := len(parts) - 1; last >= 0 && p.atom == nil && parts[last].atom == nil {
			parts[last].plain += p.plain
			continue
		}
		parts = append(parts, p)
	}
	return &Secret{parts: parts}
}

// HoldsSecret reports whether o is a secret or an array or hash with one
// anywhere inside. It visits each array and hash once, so a value that
// shares parts costs what its nodes hold, not its paths.
func HoldsSecret(o Object) bool {
	seen := map[Object]bool{}
	stack := []Object{o}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch v := v.(type) {
		case *Secret:
			return true
		case *Array:
			if seen[v] {
				continue
			}
			seen[v] = true
			stack = append(stack, v.Elements...)
		case *Hash:
			if seen[v] {
				continue
			}
			seen[v] = true
			for _, p := range v.Pairs {
				stack = append(stack, p.Value)
			}
		}
	}
	return false
}
