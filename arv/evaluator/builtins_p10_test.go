package evaluator

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/delavalom/arvlang/arv/value"
)

// p10BuiltinCases call every lane L2 builtin, its errors and callbacks,
// where a value, an error's position, steps or bytes could differ between
// the engines. FuzzEnginesAgreeSource starts from them too.
var p10BuiltinCases = []string{
	`[contains("abc", "b"), starts_with("abc", "a"), ends_with("abc", "c"), replace("a.b.c", ".", "--")]`,
	`[trim("  x "), upper("ab"), lower("AB"), join(["a", "b"], ","), slice("hello", 1, 4), slice([1, 2, 3], 1, 3)]`,
	`let rows = [["id", "name"], ["1", "a,b"]]; join(map(rows, fn(r) { join(r, ",") }), "\n")`,
	`[keys({"b": 1, "a": 2}), values({"b": 1, "a": 2}), has({"a": 1}, "a"), sort([3, 1, 2]), sort(["b", "a"])]`,
	`[range(3), range(2, 5), len(range(500)), parse_int("-42")]`,
	`match parse_int("4x") { ok(n) => n, err(e) => [e.kind, e.message, e.pos] }`,
	`reduce(filter(map(range(20), fn(i) { i * i }), fn(x) { x > 10 }), 0, fn(a, x) { a + x })`,
	`map([1, 0], fn(x) { 10 / x })`,
	`filter([1], fn(x) { x })`,
	`let f = fn() { map([1, 2], fn(x) { if (x == 2) { return 9 } else { x } }) }; f()`,
	`slice("é", 1, 2)`,
	`range(1099511627776)`,
	`join(["a", 1], ",")`,
	`sort([1, "a"])`,
	`map(range(50), fn(i) { str(i) + "," })`,
	`let words = split("b a c a", " "); [sort(words), len(filter(words, fn(w) { w == "a" }))]`,
}

// Both engines agree on values, errors, positions, steps and bytes.
func TestP10BuiltinsEnginesAgree(t *testing.T) {
	for _, src := range p10BuiltinCases {
		sameOnBothEngines(t, src)
	}
}

// FuzzStringBuiltins checks the string builtins against Go's own
// functions on any bytes, valid UTF-8 or not: each result is right, and
// each charges exactly the bytes it builds.
func FuzzStringBuiltins(f *testing.F) {
	f.Add("a,b,c", ",", ";", 1, 3)
	f.Add("ÀÉ ɐ ı", "É", "", 0, 2)
	f.Add("\xff\xc3a\xe2\x82", "\x82", "é", 2, 4)
	f.Add("", "x", "yy", 0, 0)
	f.Fuzz(func(t *testing.T, s, a, b string, i, j int) {
		str := func(x string) *value.String { return &value.String{Value: x} }
		var charged int64
		charge := func(n int64) error { charged += n; return nil }
		// exact checks a result built from in: in itself costs nothing,
		// a new string exactly its bytes.
		exact := func(name string, in *value.String, got value.Object, want string) {
			t.Helper()
			r, ok := got.(*value.String)
			if !ok || r.Value != want {
				t.Fatalf("%s: got %q, want %q", name, got.Inspect(), want)
			}
			if wantCharge := int64(len(want)); r == in && charged != 0 || r != in && charged != wantCharge {
				t.Fatalf("%s(%q): charged %d for %d bytes", name, s, charged, len(want))
			}
			charged = 0
		}
		in := str(s)
		exact("upper", in, upper(nil, charge, in), strings.ToUpper(s))
		exact("lower", in, lower(nil, charge, in), strings.ToLower(s))
		exact("join", in, join(nil, charge, &value.Array{Elements: []value.Object{in, str(a)}}, str(b)), s+b+a)
		if a != "" {
			exact("replace", in, replace(nil, charge, in, str(a), str(b)), strings.ReplaceAll(s, a, b))
		}
		got := slice(nil, charge, str(s), value.Int(int64(i)), value.Int(int64(j)))
		charged = 0
		if 0 <= i && i <= j && j <= len(s) {
			r, ok := got.(*value.String)
			cut := !runeBoundary(s, i) || !runeBoundary(s, j)
			switch {
			case ok == cut:
				t.Fatalf("slice(%q, %d, %d) = %q, inside a character: %v", s, i, j, got.Inspect(), cut)
			case ok && r.Value != s[i:j]:
				t.Fatalf("slice(%q, %d, %d) = %q", s, i, j, r.Value)
			case ok && utf8.ValidString(s) && !utf8.ValidString(r.Value):
				t.Fatalf("slice(%q, %d, %d) = %q cut a valid string into an invalid one", s, i, j, r.Value)
			}
		} else if !isError(got) {
			t.Fatalf("slice(%q, %d, %d) = %q, want an error", s, i, j, got.Inspect())
		}
		for _, c := range []struct {
			name string
			want bool
		}{{"contains", strings.Contains(s, a)}, {"starts_with", strings.HasPrefix(s, a)}, {"ends_with", strings.HasSuffix(s, a)}} {
			if got := builtins[c.name].Fn(nil, str(s), str(a)); got != nativeBoolToBooleanObject(c.want) {
				t.Fatalf("%s(%q, %q) = %s", c.name, s, a, got.Inspect())
			}
		}
	})
}

// runeBoundary is the oracle for slice's cuts: k is where a character
// starts or the text ends, decoding from the start as len counts (a byte
// that is not valid UTF-8 is a character of its own).
func runeBoundary(s string, k int) bool {
	for p := 0; p < len(s); {
		if p == k {
			return true
		}
		_, w := utf8.DecodeRuneInString(s[p:])
		p += w
	}
	return k == len(s)
}
