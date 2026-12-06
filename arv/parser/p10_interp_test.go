package parser

import (
	"testing"

	"github.com/delavalom/arvlang/arv/ast"
)

// Phase 10: an expression in ${...} may hold string literals. They are
// lexed where they sit, so their positions are real, and a brace, a quote
// or a // inside one does not end the ${.
func TestStringLiteralsInInterpolation(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`"${join(xs, ", ")}"`, `$str(join(xs, , ))`},
		{`"<${"}"}>"`, `((< + $str(})) + >)`},
		{`"${ "a" + "b" }"`, `$str((a + b))`},
		{`"${ f("http://x") }"`, `$str(f(http://x))`},
		{`"${ {"k": 1}.k }"`, `$str(({k:1}[k]))`},
		{`"${ "\${n}" }"`, `$str(\${n})`}, // String prints the literal as written
		{"\"${ x // \"}\n }\"", `$str(x)`},
	} {
		if got := printed(t, tt.input); got != tt.want {
			t.Errorf("%q printed %q, want %q", tt.input, got, tt.want)
		}
	}
	prog := mustParse(t, "let s =\n  \"a ${f(x, \", \")} b\";")
	call := prog.Statements[0].(*ast.LetStatement).Value.(*ast.InfixExpression).Left.(*ast.InfixExpression).Right.(*ast.CallExpression)
	inner := call.Arguments[0].(*ast.CallExpression).Arguments[1].(*ast.StringLiteral)
	if line, col := ast.Pos(inner); inner.Value != ", " || line != 2 || col != 13 {
		t.Errorf("inner string %q at %d:%d, want \", \" at 2:13", inner.Value, line, col)
	}
}

// A string inside ${...} may not interpolate itself: strings nest one
// level only. The error is at the inner ${. An escaped \${ is fine.
func TestNestedInterpolationIsAnError(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`"${ f("${x}") }"`, "a string inside ${...} cannot hold ${...}; bind it with let first (at 1:8)"},
		{"\"${\n  \"a ${b}\" }\"", "a string inside ${...} cannot hold ${...}; bind it with let first (at 2:6)"},
		{`"${ fn() { "${x}" }() }"`, "a string inside ${...} cannot hold ${...}; bind it with let first (at 1:13)"},
		{`"${ "a" + 1 +  }"`, "no prefix parse function for EOF found (at 1:16)"},
	} {
		if errs := parse(tt.input); len(errs) == 0 || errs[0] != tt.want {
			t.Errorf("%q: errors %q, want first %q", tt.input, errs, tt.want)
		}
	}
	// After the string, interpolation works again at the top level.
	if errs := parse(`"${ "a" }"; "${b}"`); len(errs) != 0 {
		t.Errorf("errors %q", errs)
	}
}
