package evaluator

import (
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

func TestStringBuiltins(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`contains("issue: bug", "bug")`, `true`},
		{`contains("issue", "bug")`, `false`},
		{`contains("abc", "")`, `true`},
		{`contains("", "")`, `true`},
		{`starts_with("v1.2", "v")`, `true`},
		{`starts_with("v1.2", "1")`, `false`},
		{`ends_with("data.csv", ".csv")`, `true`},
		{`ends_with("csv", "data.csv")`, `false`},
		{`replace("a,b,c", ",", ";")`, `a;b;c`},
		{`replace("aaa", "aa", "b")`, `ba`},
		{`replace("abc", "x", "y")`, `abc`},
		{`replace("a-b", "-", "")`, `ab`},
		{`replace("", "x", "y")`, ``},
		{`len(trim("  a b  "))`, `3`},
		{"trim(\"\\t x \\r\\n\")", `x`},    // escapes (Phase 10): a tab, a CR and a newline
		{"trim(\"\\q x \\d\")", `\q x \d`}, // an unknown escape stays as written
		{"trim(\"\t x \r\n\")", `x`},
		{`trim("")`, ``},
		{`upper("Arv 1x")`, `ARV 1X`},
		{`lower("Arv 1X")`, `arv 1x`},
		{`upper("ǆ ß é")`, `Ǆ ß É`},
		{`lower("ÀÉ")`, `àé`},
		{`join(["a", "b", "c"], ",")`, `a,b,c`},
		{`join([], ",")`, ``},
		{`join(["only"], ", ")`, `only`},
		{`join(["", ""], "")`, ``},
		{`join(["x", "y"], "")`, `xy`},
		{`slice("hello", 1, 3)`, `el`},
		{`slice("hello", 0, 5)`, `hello`},
		{`slice("hello", 5, 5)`, ``},
		{`slice("hello", 2, 2)`, ``},
		{`slice([1, 2, 3, 4], 1, 3)`, `[2, 3]`},
		{`slice([1, 2, 3], 0, 0)`, `[]`},
		{`slice([], 0, 0)`, `[]`},
		{`slice("é!", 0, 2)`, `é`},
		{`slice("é!", 2, 3)`, `!`},
	} {
		if _, got := runOut(t, tc.in); got.Inspect() != tc.want {
			t.Errorf("%s = %s, want %s", tc.in, got.Inspect(), tc.want)
		}
	}
}

func TestStringBuiltinErrors(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`contains("a")`, `contains: want 2 arguments, got 1`},
		{`contains(1, "a")`, `contains: want (STRING, STRING), got (INTEGER, STRING)`},
		{`starts_with("a", ["a"])`, `starts_with: want (STRING, STRING), got (STRING, ARRAY)`},
		{`ends_with()`, `ends_with: want 2 arguments, got 0`},
		{`replace("a", "b")`, `replace: want 3 arguments, got 2`},
		{`replace("a", "b", 1)`, `replace: want (STRING, STRING, STRING), got (STRING, STRING, INTEGER)`},
		{`replace("abc", "", "-")`, `replace: old is empty`},
		{`trim(1)`, `trim: argument must be STRING, got INTEGER`},
		{`trim("a", "b")`, `trim: want 1 argument, got 2`},
		{`upper(puts())`, `upper: argument must be STRING, got NIL`},
		{`lower()`, `lower: want 1 argument, got 0`},
		{`join("abc", ",")`, `join: want (ARRAY, STRING), got (STRING, STRING)`},
		{`join(["a"])`, `join: want 2 arguments, got 1`},
		{`join(["a", "b", 3], ",")`, `join: element 2 is INTEGER, want STRING`},
		{`join(["a", ["b"]], ",")`, `join: element 1 is ARRAY, want STRING`},
		{`slice("abc", 1)`, `slice: want 3 arguments, got 2`},
		{`slice(5, 0, 1)`, `slice: want (STRING or ARRAY, INTEGER, INTEGER), got (INTEGER, INTEGER, INTEGER)`},
		{`slice("abc", "0", 1)`, `slice: want (STRING or ARRAY, INTEGER, INTEGER), got (STRING, STRING, INTEGER)`},
		{`slice("abc", -1, 2)`, `slice: 0 <= start <= end <= 3 does not hold for start -1, end 2`},
		{`slice("abc", 0, 4)`, `slice: 0 <= start <= end <= 3 does not hold for start 0, end 4`},
		{`slice("abc", 2, 1)`, `slice: 0 <= start <= end <= 3 does not hold for start 2, end 1`},
		{`slice([1], 0, 2)`, `slice: 0 <= start <= end <= 1 does not hold for start 0, end 2`},
		{`slice("é", 1, 2)`, `slice: index 1 is inside the UTF-8 encoding of a character`},
		{`slice("aé", 0, 2)`, `slice: index 2 is inside the UTF-8 encoding of a character`},
	} {
		_, got := runOut(t, tc.in)
		if e, ok := got.(*value.Error); !ok || e.Message != tc.want || e.ErrKind() != runtime.KindRuntime {
			t.Errorf("%s = %s, want runtime error %q", tc.in, got.Inspect(), tc.want)
		}
	}
}

// Invalid UTF-8 can be cut anywhere a valid encoding is not crossed: a
// stray byte is a character of its own, as len counts it.
func TestSliceInvalidUTF8(t *testing.T) {
	call := func(s string, i, j int64) value.Object {
		return sliceOf(&value.String{Value: s}, i, j, func(int64) error { return nil })
	}
	for _, tc := range []struct {
		s    string
		i, j int64
		want string
		ok   bool
	}{
		{"\xff\x80a", 1, 3, "\x80a", true},
		{"\x80\x80", 1, 2, "\x80", true},
		{"a\xc3", 1, 2, "\xc3", true},         // a lead byte with nothing after it
		{"\xe2\x82x", 1, 3, "\x82x", true},    // a cut sequence is no sequence
		{"\xef\xbf\xbd", 1, 3, "", false},     // U+FFFD written out is a character
		{"\xf0\x9f\x98\x80", 3, 4, "", false}, // inside a 4-byte rune
	} {
		got := call(tc.s, tc.i, tc.j)
		s, isStr := got.(*value.String)
		if tc.ok != isStr || (isStr && s.Value != tc.want) {
			t.Errorf("slice(%q, %d, %d) = %q, want %q (ok %v)", tc.s, tc.i, tc.j, got.Inspect(), tc.want, tc.ok)
		}
	}
}

// costOf is what call charges once pre has run: the least alloc limit
// under which pre then call runs, less the least under which pre alone
// does. A builtin that charges before it builds fails one byte under.
func costOf(t *testing.T, pre, call string) int64 {
	t.Helper()
	least := func(src string) int64 {
		lo, hi := int64(1), int64(1<<24)
		for lo < hi {
			mid := (lo + hi) / 2
			if e, ok := runCapsIn(t, mid, runtime.NewCapSet(), src).(*value.Error); ok && e.ErrKind() == runtime.KindBudget {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return lo
	}
	const pad = "[0]; " // 16 bytes, so neither least is the floor of 1
	return least(pad+pre+call) - least(pad+pre+"0")
}

type costCase struct {
	pre, call string
	cost      int64
}

func checkCosts(t *testing.T, cases []costCase) {
	t.Helper()
	for _, tc := range cases {
		if got := costOf(t, tc.pre, tc.call); got != tc.cost {
			t.Errorf("%s%s charged %d, want %d", tc.pre, tc.call, got, tc.cost)
		}
	}
}

// Each builtin charges exactly what it builds, before it builds it. A
// result that shares its input's bytes costs a String header
// (stringHeaderSize); one that is the input itself costs nothing.
func TestStringBuiltinsCharge(t *testing.T) {
	checkCosts(t, []costCase{
		{"", `replace("a,b,c", ",", ";;")`, 7},
		{"", `upper("abc")`, 3},
		{"", `lower("ÀB")`, 3},
		{"", `upper("ɐ")`, 3}, // U+0250 upper is U+2C6F: 2 bytes become 3
		{`let xs = ["ab", "c", "d"]; `, `join(xs, ", ")`, 8},
		{"", `trim(" a ")`, stringHeaderSize},
		{"", `slice("abc", 0, 2)`, stringHeaderSize},
		{`let xs = [1, 2, 3]; `, `slice(xs, 0, 2)`, 2 * arrayElemSize},
		{"", `replace("abc", "x", "y")`, 0},
		{"", `trim("abc")`, 0},
		{"", `slice("abc", 0, 3)`, 0},
		{"", `contains("abc", "b")`, 0},
		{"", `starts_with("a", "a")`, 0},
		{"", `ends_with("a", "a")`, 0},
		{`let xs = []; `, `join(xs, ",")`, 0},
	})
}

// upper and lower know their result's length before they build it,
// invalid UTF-8 included (each bad byte becomes U+FFFD, 3 bytes).
func TestCaseLengthIsExact(t *testing.T) {
	for _, s := range []string{"", "abc", "ÀÉ", "ɐ", "ı", "İ", "ſ", "\xff", "a\xc3", "\xef\xbf\xbd", "ǆ", "ᾳ"} {
		for _, c := range []struct {
			name string
			fn   value.ChargingFunction
		}{{"upper", upper}, {"lower", lower}} {
			var charged int64
			got := c.fn(nil, func(n int64) error { charged += n; return nil }, &value.String{Value: s})
			r, ok := got.(*value.String)
			if !ok || int64(len(r.Value)) != charged {
				t.Errorf("%s(%q) = %q, charged %d", c.name, s, got.Inspect(), charged)
			}
		}
	}
}

// A secret (lane L3) or any other non-string is refused by type.
func TestStringBuiltinsRefuseNonStrings(t *testing.T) {
	for _, src := range []string{`contains(fn() {1}, "a")`, `upper({"a": 1})`, `join([true], "")`, `trim(net("x"))`} {
		if _, got := runOut(t, src); !isError(got) {
			t.Errorf("%s = %s, want an error", src, got.Inspect())
		}
	}
}
