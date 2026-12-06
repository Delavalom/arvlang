package lexer

import (
	"testing"

	"github.com/delavalom/arvlang/arv/token"
)

// Phase 10 (demo D6): \" does not end a string and \\ is one unit, so
// "a\\" ends at its last quote and "\\${x}" interpolates. The literal
// keeps the text as written; the parser turns escapes into characters.
func TestEscapesInStrings(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  []string
	}{
		{`"say \"hi\"" + x`, []string{`say \"hi\"`, "+", "x"}},
		{`"a\\" + b`, []string{`a\\`, "+", "b"}},
		{`"\\" "\""`, []string{`\\`, `\"`}},
		{`"\\${x}" y`, []string{`\\${x}`, "y"}},
		{`"\\\${x}" y`, []string{`\\\${x}`, "y"}},
		{`"a\nb\tc"`, []string{`a\nb\tc`}},
		{`"${ f("a") } \" ${ g }"`, []string{`${ f("a") } \" ${ g }`}},
	} {
		l := New(tt.input)
		var got []string
		for tok := l.NextToken(); tok.Type != token.EOF; tok = l.NextToken() {
			got = append(got, tok.Literal)
		}
		if len(got) != len(tt.want) {
			t.Errorf("%s: tokens %q, want %q", tt.input, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("%s: tokens %q, want %q", tt.input, got, tt.want)
				break
			}
		}
	}
}
