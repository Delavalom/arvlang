package parser

import (
	"testing"

	"github.com/delavalom/arvlang/arv/ast"
)

// Phase 10 (demo D6): \n, \t, \r, \" and \\ in a string literal are a
// newline, a tab, a carriage return, a quote and a backslash, in plain
// strings, around ${...} and in strings inside ${...}. \${ is still a
// literal ${. Any other backslash stays as written, so older programs
// mean what they meant.
func TestStringEscapes(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{`"a\nb"`, "a\nb"},
		{`"a\tb\r"`, "a\tb\r"},
		{`"say \"hi\""`, `say "hi"`},
		{`"C:\\dir\\"`, `C:\dir\`},
		{`"\q\d"`, `\q\d`},
		{`"\${x}"`, "${x}"},
		{`"\\\${x}"`, `\${x}`},
		{`"tab\t\${x}"`, "tab\t${x}"},
	} {
		prog := mustParse(t, tt.input+";")
		lit, ok := prog.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.StringLiteral)
		if !ok || lit.Value != tt.want {
			t.Errorf("%s: got %#v, want the string %q", tt.input, prog.Statements[0], tt.want)
		}
	}
	// Around and inside ${...}.
	for _, tt := range []struct{ input, want string }{
		{`"a\n${x}\t"`, "((a\n + $str(x)) + \t)"},
		{`"\\${x}"`, `(\ + $str(x))`},
		{`"${join(xs, "\n")}"`, `$str(join(xs, \n))`}, // String prints a literal as written
	} {
		if got := printed(t, tt.input); got != tt.want {
			t.Errorf("%s printed %q, want %q", tt.input, got, tt.want)
		}
	}
	// The value of a string inside ${...} has its escapes made characters.
	prog := mustParse(t, `"${join(xs, "\n")}";`)
	call := prog.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.CallExpression)
	inner := call.Arguments[0].(*ast.CallExpression).Arguments[1].(*ast.StringLiteral)
	if inner.Value != "\n" {
		t.Errorf("the inner string's value is %q, want a newline", inner.Value)
	}
}
