package parser

import (
	"testing"

	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/lexer"
)

// Phase 10 control-flow syntax: else if, while, break and continue.

// else if is sugar for else { if ... }: the same tree, the same size.
func TestElseIfIsElseBlockWithIf(t *testing.T) {
	for _, tt := range []struct{ sugar, plain string }{
		{`if (a) { 1 } else if (b) { 2 }`, `if (a) { 1 } else { if (b) { 2 } }`},
		{`if (a) { 1 } else if (b) { 2 } else { 3 }`, `if (a) { 1 } else { if (b) { 2 } else { 3 } }`},
		{`if (a) { 1 } else if (b) { 2 } else if (c) { 3 } else { 4 }`,
			`if (a) { 1 } else { if (b) { 2 } else { if (c) { 3 } else { 4 } } }`},
		{`let x = if (a) { 1 } else if (b) { 2 }; x`, `let x = if (a) { 1 } else { if (b) { 2 } }; x`},
	} {
		s, p := mustParse(t, tt.sugar), mustParse(t, tt.plain)
		if s.String() != p.String() {
			t.Errorf("%s\n printed %q\n want    %q", tt.sugar, s.String(), p.String())
		}
		if s.Nodes != p.Nodes {
			t.Errorf("%s: %d nodes, its expansion %d", tt.sugar, s.Nodes, p.Nodes)
		}
	}
}

// The nested if keeps its own position: its block and statement sit at
// the second if, so errors inside it point there.
func TestElseIfPositions(t *testing.T) {
	prog := mustParse(t, "if (a) { 1 }\nelse if (b) { 2 }")
	outer := prog.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression)
	block := outer.Alternative
	inner := block.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression)
	for _, c := range []struct {
		what      string
		node      ast.Node
		line, col int
	}{{"block", block, 2, 6}, {"statement", block.Statements[0], 2, 6}, {"inner if", inner, 2, 6}, {"inner condition", inner.Condition, 2, 10}} {
		if line, col := ast.Pos(c.node); line != c.line || col != c.col {
			t.Errorf("%s at %d:%d, want %d:%d", c.what, line, col, c.line, c.col)
		}
	}
}

func TestElseIfSyntaxErrors(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`if (a) { 1 } else if b { 2 }`, "expected next token to be (, got IDENT instead (at 1:22)"},
		{`if (a) { 1 } else if (b) 2`, "expected next token to be {, got INT instead (at 1:26)"},
		{`if (a) { 1 } else if (b) { 2 } else 3`, "expected next token to be {, got INT instead (at 1:37)"},
		{"if (a) { 1 } else\nif (b) {", "expected next token to be }, got EOF instead (at 2:9)"},
		{`if (a) { 1 } else else { 2 }`, "expected next token to be {, got ELSE instead (at 1:19)"},
	} {
		if errs := parse(tt.input); len(errs) == 0 || errs[0] != tt.want {
			t.Errorf("%q: errors %q, want first %q", tt.input, errs, tt.want)
		}
	}
}

func TestParseWhile(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`while (x) { y }`, `while (x) { y }`},
		{`while (i < 3) { let i = i + 1; }`, `while ((i < 3)) { let i = (i + 1); }`},
		{`let v = while (false) { };`, `let v = while (false) {  };`},
		{`while (true) { break }`, `while (true) { break }`},
		{`while (true) { continue; }`, `while (true) { continue }`},
	} {
		if got := mustParse(t, tt.input).String(); got != tt.want {
			t.Errorf("%q printed %q, want %q", tt.input, got, tt.want)
		}
	}
	prog := mustParse(t, "\n  while (go) { puts(1) }")
	w, ok := prog.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.WhileExpression)
	if !ok || w.Condition.String() != "go" || len(w.Body.Statements) != 1 {
		t.Fatalf("bad node: %#v", prog.Statements[0])
	}
	if line, col := ast.Pos(w); line != 2 || col != 3 {
		t.Errorf("Pos = %d:%d, want 2:3", line, col)
	}
}

func TestWhileSyntaxErrors(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`while x { y }`, "expected next token to be (, got IDENT instead (at 1:7)"},
		{`while (x) y`, "expected next token to be {, got IDENT instead (at 1:11)"},
		{`while (x { y }`, "expected next token to be ), got { instead (at 1:10)"},
		{`while () { y }`, "no prefix parse function for ) found (at 1:8)"},
	} {
		if errs := parse(tt.input); len(errs) == 0 || errs[0] != tt.want {
			t.Errorf("%q: errors %q, want first %q", tt.input, errs, tt.want)
		}
	}
}

// break and continue are statements, allowed wherever the innermost
// enclosing loop body of the same function reaches: nested blocks, ifs,
// let values, arguments, ${...}, match arms and scope bodies.
func TestBreakAndContinueInsideLoops(t *testing.T) {
	for _, src := range []string{
		`for x in xs { break }`,
		`for x in xs { continue; x }`,
		`while (true) { if (a) { break } else { continue } }`,
		`while (true) { let v = if (a) { break } else { 1 }; v }`,
		`for x in xs { f(if (a) { continue } else { x }) }`,
		`for x in xs { "${if (a) { break } else { x }}" }`,
		`for x in xs { match x { ok(v) => if (v) { break } else { v }, err(e) => if (true) { continue } else { e } } }`,
		`for x in xs { scope { if (x) { break } else { 1 } } }`,
		`for x in xs { while (x) { break }; continue }`,
		`let f = fn() { for x in xs { break } }`,
		`for x in xs { let f = fn() { while (true) { break } }; break }`,
		`for x in xs { while (if (x) { break } else { false }) { } }`,
		`while (a) { for x in (if (b) { break } else { [] }) { } }`,
	} {
		if _, errs := checkErrors(t, src); len(errs) > 0 {
			t.Errorf("%q: errors %q", src, errs)
		}
	}
}

// Outside any loop, or inside a function the loop is outside of, break
// and continue are parse errors, at the keyword. A while condition and a
// for iterable are not inside their own loop.
func TestBreakAndContinueOutsideLoops(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`break`, "break outside a loop (at 1:1)"},
		{`1; continue;`, "continue outside a loop (at 1:4)"},
		{`if (a) { break }`, "break outside a loop (at 1:10)"},
		{`let f = fn() { continue }`, "continue outside a loop (at 1:16)"},
		{`for x in xs { let f = fn() { break }; f() }`, "break cannot leave the function it is in (at 1:30)"},
		{`while (true) { fn() { continue }() }`, "continue cannot leave the function it is in (at 1:23)"},
		{`while (if (a) { break } else { true }) { }`, "break outside a loop (at 1:17)"},
		{`for x in (if (a) { continue } else { [] }) { }`, "continue outside a loop (at 1:20)"},
		{`"${if (a) { break } else { 1 }}"`, "break outside a loop (at 1:13)"},
		{`for x in xs { 1 }; break`, "break outside a loop (at 1:20)"},
	} {
		if errs := parse(tt.input); len(errs) == 0 || errs[0] != tt.want {
			t.Errorf("%q: errors %q, want first %q", tt.input, errs, tt.want)
		}
	}
}

// mustParse parses src and fails the test on any error.
func mustParse(t *testing.T, src string) *ast.Program {
	t.Helper()
	p := New(lexer.New(src))
	prog := p.ParseProgram()
	checkParserErrors(t, p)
	return prog
}
