package evaluator

import (
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
)

// Phase 10 control flow on both engines: else if, while, break and
// continue. Each case gives its value and output; nothing after a break
// or continue runs, as nothing after a return does (A1).
var loopCases = []returnCase{
	// else if
	{"else if picks the first true branch", `let f = fn(n) { if (n == 1) { "one" } else if (n == 2) { "two" } else if (n == 3) { "three" } else { "many" } }; [f(1), f(2), f(3), f(4)]`, `[one, two, three, many]`, ""},
	{"else if without else", `if (false) { 1 } else if (false) { 2 }`, "nil", ""},
	{"else if: only true counts as true", `if (1) { "a" } else if ("s") { "b" } else if (true) { "c" } else { "d" }`, "c", ""},
	{"else if: later conditions do not run", `if (true) { 1 } else if (puts("no")) { 2 }`, "1", ""},
	{"else if condition error", `if (false) { 1 } else if (1 / 0) { 2 }`, "ERROR: division by zero", ""},

	// while
	{"while counts", `let i = 0; while (i < 5) { let i = i + 1 }; i`, "5", ""},
	{"while is nil", `let i = 0; while (i < 2) { let i = i + 1; i }`, "nil", ""},
	{"while false never runs", `while (false) { puts("no") }`, "nil", ""},
	{"while: only true counts as true", `while (1) { puts("no") }; while ("s") { puts("no") }`, "nil", ""},
	{"while condition error", `while (1 / 0) { puts("no") }`, "ERROR: division by zero", ""},
	{"while body error", `let i = 0; while (i < 3) { let i = i + 1; if (i == 2) { 1 / 0 } }`, "ERROR: division by zero", ""},
	{"while prints each turn", `let i = 0; while (i < 3) { puts(i); let i = i + 1 }`, "nil", "0\n1\n2\n"},

	// break and continue in while
	{"break leaves while", `let i = 0; while (true) { let i = i + 1; if (i == 3) { break }; puts(i) }; i`, "3", "1\n2\n"},
	{"continue skips the rest", `let i = 0; let s = 0; while (i < 5) { let i = i + 1; if (i == 2) { continue }; let s = s + i }; s`, "13", ""},
	{"break in a nested while leaves only it", `let i = 0; let n = 0; while (i < 3) { let i = i + 1; while (true) { let n = n + 1; break } }; n`, "3", ""},

	// break and continue in for
	{"continue leaves the element out", `for x in [1, 2, 3, 4] { if (x == 2) { continue }; x * 10 }`, "[10, 30, 40]", ""},
	{"break keeps what was collected", `for x in [1, 2, 3, 4] { if (x == 3) { break }; x }`, "[1, 2]", ""},
	{"break at once is empty", `for x in [1, 2] { break }`, "[]", ""},
	{"continue every time is empty", `for x in [1, 2] { continue }`, "[]", ""},
	{"break in an inner for", `for x in [1, 2] { for y in [1, 2, 3] { if (y > x) { break }; [x, y] } }`, "[[[1, 1]], [[2, 1], [2, 2]]]", ""},
	{"for inside while", `let n = 0; while (n < 2) { let n = n + 1; for x in [1, 2, 3] { if (x == 2) { break }; puts(x) } }`, "nil", "1\n1\n"},

	// the value positions a return leaves a function from (A1)
	{"break from a let value", `for x in [1, 2, 3] { let v = if (x == 2) { break } else { x }; puts(v); v }`, "[1]", "1\n"},
	{"continue from a call argument", `for x in [1, 2, 3] { puts(if (x == 2) { continue } else { x }); x }`, "[1, 3]", "1\n3\n"},
	{"break from an interpolation", `for x in [1, 2] { "<${if (x == 2) { break } else { x }}>" }`, "[<1>]", ""},
	{"continue from a match arm", `for x in [1, 2, 3] { match x { ok(v) => if (v == 2) { continue } else { v }, err(e) => e } }`, "[1, 3]", ""},
	{"break from a match subject", `for x in [1, 2] { match (if (x == 2) { break } else { x }) { ok(v) => v, err(e) => "err" } }`, "[1]", ""},
	{"a jump in a match subject is never bound", `for x in [1, 2] { match (if (x == 2) { break } else { x }) { ok(v) => "m", err(e) => "e" } }`, "[m]", ""},
	{"break from a nested block", `for x in [1, 2] { if (true) { if (x == 2) { break } } ; x }`, "[1]", ""},
	{"continue from an operand", `for x in [1, 2, 3] { 10 + (if (x == 2) { continue } else { x }) }`, "[11, 13]", ""},
	{"break from an array element", `for x in [1, 2] { [x, if (x == 2) { break } else { 0 }, puts("later")] }`, "[[1, 0, nil]]", "later\n"},
	{"continue from a hash value", `for x in [1, 2] { {"k": if (x == 1) { continue } else { x }}.k }`, "[2]", ""},
	{"break from an index", `for x in [0, 1] { [7, 8][if (x == 1) { break } else { x }] }`, "[7]", ""},
	{"break from a scope body", `for x in [1, 2, 3] { scope { if (x == 2) { break }; x } }`, "[1]", ""},
	{"break from a scope option", `for x in [1, 2] { scope (steps: if (x == 2) { break } else { 1000 }) { x } }`, "[1]", ""},
	{"break from a while condition leaves the outer loop", `for x in [1, 2] { while (if (x == 2) { break } else { false }) { }; x }`, "[1]", ""},
	{"break from a for iterable leaves the outer loop", `let i = 0; while (true) { let i = i + 1; for y in (if (i == 3) { break } else { [i] }) { y } }; i`, "3", ""},

	// return still leaves the function
	{"return from while", `let f = fn() { let i = 0; while (true) { let i = i + 1; if (i == 4) { return i * 10 } } }; f()`, "40", ""},
	{"return from for", `let f = fn() { for x in [1, 2, 3] { if (x == 2) { return "out" }; puts(x) } }; f()`, "out", "1\n"},
	{"a loop in a function called from a loop", `let f = fn(n) { for x in [1, 2, 3] { if (x > n) { break }; x } }; for n in [1, 2] { f(n) }`, "[[1], [1, 2]]", ""},

	// string literals inside ${...}
	{"string literal in interpolation", `let xs = ["a", "b"]; "${xs[0] + ", " + xs[1]}"`, "a, b", ""},
	{"brace in an inner string", `"<${"}" + "{"}>"`, "<}{>", ""},
	{"escape in an inner string", `"${ "\${n}" }"`, "${n}", ""},
	{"builtin call with string args", `"${len(split("a,b,c", ","))}"`, "3", ""},
}

func TestLoopCases(t *testing.T) {
	for _, c := range loopCases {
		t.Run(c.name, func(t *testing.T) {
			for _, walk := range []bool{true, false} {
				o := runEngine(t, walk, c.src, runtime.Limits{})
				if o.inspect != c.want || o.out != c.out {
					t.Errorf("walk=%v: got %s, output %q; want %s, output %q\n%s", walk, o.inspect, o.out, c.want, c.out, c.src)
				}
			}
		})
	}
}

// Both engines agree on each case under tight limits too, and charge the
// same steps and bytes (Phase 8.4).
func TestLoopCasesAgreeOnBothEngines(t *testing.T) {
	for _, c := range loopCases {
		t.Run(c.name, func(t *testing.T) { sameOnBothEngines(t, c.src) })
	}
}
