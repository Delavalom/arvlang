package lexer

import (
	"testing"

	"github.com/delavalom/arvlang/arv/token"
)

// Phase 10: a string literal may sit inside ${...}. The lexer ends the
// outer string at the quote after the } that closes each ${, not at the
// first quote, so "${join(xs, ", ")}" is one STRING token.
func TestStringLiteralsInsideInterpolation(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  []string // the tokens' literals; STRING literals are the text between the quotes
	}{
		{`"a${join(xs, ", ")}b"`, []string{`a${join(xs, ", ")}b`}},
		{`"${"}"}"`, []string{`${"}"}`}},
		{`"${"{"}"`, []string{`${"{"}`}},
		{`"${ "//" }" + x`, []string{`${ "//" }`, "+", "x"}},
		{"\"${ a // \"q\n }\" b", []string{"${ a // \"q\n }", "b"}},
		{`"${a}" "${b}"`, []string{`${a}`, `${b}`}},
		{`"${ {"k": "v"}.k }"`, []string{`${ {"k": "v"}.k }`}},
		{`"${ f("\${") }"`, []string{`${ f("\${") }`}},
		// \${ is a literal ${: its quote ends the string as before
		{`"\${" + "x"`, []string{`\${`, "+", "x"}},
		{`"\\${x}"`, []string{`\\${x}`}},
		// a ${ that never closes: the string ends at its first quote,
		// as it always did, and the parser reports the open ${
		{`"${x" + "y"`, []string{`${x`, "+", "y"}},
		{`"${ "a" `, []string{`${ `, "a", " "}},
	} {
		l := New(tt.input)
		var got []string
		for {
			tok := l.NextToken()
			if tok.Type == token.EOF {
				break
			}
			got = append(got, tok.Literal)
		}
		if len(got) != len(tt.want) {
			t.Errorf("%q: tokens %q, want %q", tt.input, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("%q: tokens %q, want %q", tt.input, got, tt.want)
				break
			}
		}
	}
}

// After a ${ that never closes, the rest of the input lexes strings the
// old way (each ends at its first quote), so lexing stays linear in the
// input however many open ${ it holds.
func TestUnclosedInterpolationsLexLinearly(t *testing.T) {
	src := ""
	for i := 0; i < 20000; i++ {
		src += `"${x`
	}
	l := New(src)
	n := 0
	for l.NextToken().Type != token.EOF {
		n++
	}
	if n < 20000 {
		t.Fatalf("%d tokens", n)
	}
}

// InterpEnd finds the } that closes a ${, skipping string literals and //
// comments; -1 if none does.
func TestInterpEnd(t *testing.T) {
	for _, tt := range []struct {
		s    string
		want int
	}{
		{"x}", 1},
		{"{}}", 2},
		{`"}"}`, 3},
		{"// }\n}", 5},
		{`"// }"}`, 6},
		{"x", -1},
		{`"}`, -1},
		{"// }", -1},
		{"a\x00}", -1},
	} {
		if got := InterpEnd(tt.s, 0); got != tt.want {
			t.Errorf("InterpEnd(%q) = %d, want %d", tt.s, got, tt.want)
		}
	}
}
