package evaluator

import (
	"strings"
	"testing"
	"time"

	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/token"
	"github.com/delavalom/arvlang/arv/value"
)

// I4: every turn of a while ticks the steps budget and looks for
// cancellation, so steps and timeout_ms end while (true) {} on both
// engines, with a budget error at the loop.
func TestWhileTrueIsBounded(t *testing.T) {
	for _, tt := range []struct {
		name, src, msg string
		l              runtime.Limits
	}{
		{"steps", `while (true) {}`, "steps", runtime.Limits{Steps: 5000}},
		{"steps in a scope", "scope (steps: 3000) {\n  while (true) { continue }\n}", "steps", runtime.Limits{}},
		{"timeout_ms", "scope (timeout_ms: 50) {\n  while (true) {}\n}", "timeout", runtime.Limits{}},
		{"timeout with a let", "let i = 0; scope (timeout_ms: 50) { while (true) { let i = i + 1 } }", "timeout", runtime.Limits{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, walk := range []bool{true, false} {
				start := time.Now()
				o := runEngine(t, walk, tt.src, tt.l)
				if o.kind != runtime.KindBudget || !strings.Contains(o.inspect, tt.msg) {
					t.Errorf("walk=%v: got %+v, want a %s budget error", walk, o, tt.msg)
				}
				if d := time.Since(start); d > 30*time.Second {
					t.Errorf("walk=%v: took %v", walk, d)
				}
			}
		})
	}
	// The exact steps are the same on both engines.
	sameOnBothEngines(t, `let i = 0; while (i < 50) { let i = i + 1; if (i > 40) { break } }; i`)
}

// Errors in an else if, a while condition or body point at their node.
func TestLoopErrorPositions(t *testing.T) {
	for _, tt := range []struct{ src, pos string }{
		{"if (false) { 1 }\nelse if (1 / 0) { 2 }", "2:10"},
		{"if (false) { 1 } else if (false) { 2 }\nelse { [][1] }", "2:8"},
		{"let i = 0;\nwhile (i < 1 / 0) { 1 }", "2:12"},
		{"while (true) {\n  let i = x\n}", "2:11"},
		{"for x in [1] {\n  break;\n  y\n}; z", "4:4"},
	} {
		for _, walk := range []bool{true, false} {
			if o := runEngine(t, walk, tt.src, runtime.Limits{}); o.pos != tt.pos {
				t.Errorf("walk=%v %q: error %+v, want at %s", walk, tt.src, o, tt.pos)
			}
		}
	}
}

// await for still awaits every task its body started, when continue
// leaves some elements out and when break stops the loop (I2, I5).
func TestAwaitForWithJumps(t *testing.T) {
	src := `let f = fn(x) { x * 10 };
scope { await for x in [1, 2, 3, 4, 5] { if (x == 2) { continue }; if (x == 5) { break }; spawn f(x) } }`
	for _, walk := range []bool{true, false} {
		if o := runEngine(t, walk, src, runtime.Limits{}); o.inspect != "[10, 30, 40]" || o.kind != "" {
			t.Errorf("walk=%v: %+v", walk, o)
		}
	}
	// A task started before a break in the same turn is not in the
	// array, but its scope still waits for it: the program prints it.
	src = `let f = fn(x) { puts("ran " + str(x)); x };
scope { await for x in [1, 2, 3] { let t = spawn f(x); if (x == 2) { break }; t } }`
	for _, walk := range []bool{true, false} {
		o := runEngine(t, walk, src, runtime.Limits{})
		if o.inspect != "[1]" || !strings.Contains(o.out, "ran 2") || strings.Contains(o.out, "ran 3") {
			t.Errorf("walk=%v: %+v", walk, o)
		}
	}
}

// The parser never lets a break or continue reach a function's end or the
// program's; a tree built by hand that does gets an error, not a value.
func TestJumpOutsideLoopInHandBuiltTree(t *testing.T) {
	brk := &ast.BreakStatement{Token: token.Token{Type: token.BREAK, Literal: "break", Line: 1, Col: 1}}
	cont := &ast.ContinueStatement{Token: token.Token{Type: token.CONTINUE, Literal: "continue", Line: 1, Col: 1}}
	fn := &ast.FunctionLiteral{Body: &ast.BlockStatement{Statements: []ast.Statement{cont}}}
	call := &ast.ExpressionStatement{Expression: &ast.CallExpression{Function: fn}}
	for _, tt := range []struct {
		prog *ast.Program
		want string
	}{
		{&ast.Program{Statements: []ast.Statement{brk}}, "ERROR: break outside a loop"},
		{&ast.Program{Statements: []ast.Statement{call}}, "ERROR: continue outside a loop"},
	} {
		for _, walk := range []bool{true, false} {
			var got value.Object
			onEngine(walk, func() { got = Eval(tt.prog, value.NewEnvironment()) })
			if got.Inspect() != tt.want {
				t.Errorf("walk=%v: %s, want %s", walk, got.Inspect(), tt.want)
			}
		}
	}
}
