package value

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

const canary = "tok-CANARY-7f3a9c"

func sumHex(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(h[:])
}

// A secret prints, encodes and digests without its text; only Reveal
// gives it.
func TestSecretHidesItsText(t *testing.T) {
	s := NewSecret(canary)
	if s.Type() != SECRET_VAL || s.Inspect() != "<secret>" {
		t.Fatalf("%s %s", s.Type(), s.Inspect())
	}
	if text, ok := s.Reveal(); !ok || text != canary {
		t.Fatalf("Reveal = %q, %v", text, ok)
	}
	if s.DigestText() != sumHex(canary) {
		t.Fatalf("digest %s, want the text's SHA-256", s.DigestText())
	}
	arr := &Array{Elements: []Object{&Integer{Value: 1}, s}}
	if got := arr.Inspect(); got != "[1, <secret>]" {
		t.Fatalf("Inspect = %s", got)
	}
	enc, err := Encode(s)
	if err != nil || string(enc) != `{"secret":"`+sumHex(canary)+`"}` {
		t.Fatalf("Encode = %s, %v", enc, err)
	}
	for _, b := range [][]byte{enc, EncodeRequest([]Object{arr, JoinSecret(&String{Value: "Bearer "}, s)})} {
		if strings.Contains(string(b), canary) {
			t.Fatalf("the encoding holds the text: %s", b)
		}
	}
}

// InspectChecked (what puts, str, interpolation and a tool result use)
// refuses a secret anywhere in a value.
func TestInspectCheckedRefusesASecret(t *testing.T) {
	h := NewHash(map[string]Object{"a": &Array{Elements: []Object{&String{Value: "x"}, NewSecret(canary)}}})
	for _, v := range []Object{NewSecret(canary), h, JoinSecret(NewSecret(canary), &String{Value: "!"})} {
		text, err := InspectChecked(v, func(int64) error { return nil })
		if !errors.Is(err, ErrSecret) || text != "" {
			t.Fatalf("InspectChecked = %q, %v", text, err)
		}
		if strings.Contains(err.Error(), canary) {
			t.Fatal("the error holds the text")
		}
	}
	if !HoldsSecret(h) || HoldsSecret(NewHash(map[string]Object{"a": &String{Value: canary}})) {
		t.Fatal("HoldsSecret")
	}
}

// HoldsSecret visits shared parts once: 60 levels of an array holding the
// same array twice has 2^60 paths.
func TestHoldsSecretIsLinear(t *testing.T) {
	var v Object = &Integer{Value: 1}
	for range 60 {
		v = &Array{Elements: []Object{v, v}}
	}
	if HoldsSecret(v) {
		t.Fatal("no secret in it")
	}
	if !HoldsSecret(&Array{Elements: []Object{v, NewSecret("")}}) {
		t.Fatal("a secret next to it")
	}
}

// + joins parts without the text: a replay, which knows only the hash of
// what secret_env returned, computes the same digest as the recording.
func TestJoinedSecretDigestNeedsNoText(t *testing.T) {
	str := func(s string) *String { return &String{Value: s} }
	known := NewSecret(canary)
	sum, _ := ParseDigest(sumHex(canary))
	unknown := SecretOfSum(sum)
	for _, build := range []func(s Object) Object{
		func(s Object) Object { return JoinSecret(str("Bearer "), s) },
		func(s Object) Object { return JoinSecret(JoinSecret(str("a"), s), str("b")) },
		func(s Object) Object { return JoinSecret(s, s) },
	} {
		k, u := build(known).(*Secret), build(unknown).(*Secret)
		if k.Digest() != u.Digest() {
			t.Fatal("the replay's digest differs")
		}
		if k.Digest() == known.Digest() {
			t.Fatal("a joined secret has the atom's digest")
		}
		if _, ok := u.Reveal(); ok {
			t.Fatal("an unknown part revealed")
		}
	}
	got, _ := JoinSecret(JoinSecret(str("Bearer "), known), str("!")).Reveal()
	if got != "Bearer "+canary+"!" {
		t.Fatalf("Reveal = %q", got)
	}
	// Plain parts merge, and "" adds nothing: the same text built either
	// way digests alike.
	a := JoinSecret(str("ab"), known)
	b := JoinSecret(str("a"), JoinSecret(str("b"), known))
	if a.Digest() != b.Digest() || a.Parts() != 2 {
		t.Fatalf("parts %d, %d", a.Parts(), b.Parts())
	}
	if JoinSecret(str(""), known).Digest() != known.Digest() || JoinSecret(known, str("")).Parts() != 1 {
		t.Fatal(`"" + s is not s`)
	}
	// The framing: a plain part cannot pose as an atom's hash.
	h := sum
	fake := JoinSecret(str("x"), JoinSecret(str("h"+string(h[:])), known))
	real := JoinSecret(str("x"), JoinSecret(known, known))
	if fake.Digest() == real.Digest() {
		t.Fatal("framing collision")
	}
	if JoinSecret(str("a"), str("b")) != nil || JoinSecret(known, &Integer{Value: 1}) != nil {
		t.Fatal("JoinSecret of no secret, or of an integer")
	}
}

// JoinSecretCost: SecretPartSize per part of the result plus every plain
// byte in it.
func TestJoinSecretCost(t *testing.T) {
	str := func(s string) *String { return &String{Value: s} }
	s := NewSecret(canary)
	for _, tt := range []struct {
		l, r Object
		want int64
	}{
		{str("Bearer "), s, 2*SecretPartSize + 7},
		{s, str(""), SecretPartSize},
		{s, s, 2 * SecretPartSize},
		{JoinSecret(str("ab"), s), JoinSecret(str("cd"), s), 4*SecretPartSize + 4},
		{JoinSecret(s, str("ab")), JoinSecret(str("cd"), s), 3*SecretPartSize + 4},
	} {
		n, ok := JoinSecretCost(tt.l, tt.r)
		if !ok || n != tt.want {
			t.Errorf("cost = %d, %v; want %d", n, ok, tt.want)
		}
		if got := JoinSecret(tt.l, tt.r).Parts(); int64(got)*SecretPartSize > tt.want {
			t.Errorf("%d parts", got)
		}
	}
	for _, pair := range [][2]Object{{str("a"), str("b")}, {s, &Integer{Value: 1}}, {&Nil{}, s}} {
		if _, ok := JoinSecretCost(pair[0], pair[1]); ok {
			t.Errorf("cost of %s + %s", pair[0].Type(), pair[1].Type())
		}
	}
}

// The codec: an atom round-trips as its hash; a joined secret is refused
// as an effect's result but written as its digest in a request; a bad
// digest does not decode.
func TestSecretCodec(t *testing.T) {
	v, err := Decode([]byte(`{"secret":"` + sumHex(canary) + `"}`))
	s, ok := v.(*Secret)
	if err != nil || !ok || s.DigestText() != sumHex(canary) {
		t.Fatalf("Decode = %v, %v", v, err)
	}
	if _, known := s.Reveal(); known {
		t.Fatal("a decoded secret knows its text")
	}
	joined := JoinSecret(&String{Value: "Bearer "}, NewSecret(canary))
	if _, err := Encode(joined); err == nil {
		t.Fatal("Encode of a joined secret")
	}
	if got := string(EncodeRequest([]Object{joined})); got != `[{"secret":"`+joined.DigestText()+`"}]` {
		t.Fatalf("EncodeRequest = %s", got)
	}
	good := strings.Repeat("ab", 32)
	for _, bad := range []string{
		`{"secret":"sha256:` + strings.ToUpper(good) + `"}`,
		`{"secret":"sha256:` + good[:62] + `"}`,
		`{"secret":"sha256:` + good + `00"}`,
		`{"secret":"md5:` + good + `"}`,
		`{"secret":"sha256:` + good[:63] + `g"}`,
		`{"secret":7}`,
		`{"secret":{"bytes":"AA=="}}`,
	} {
		if v, err := Decode([]byte(bad)); err == nil {
			t.Errorf("Decode(%s) = %s", bad, v.Type())
		}
	}
}
