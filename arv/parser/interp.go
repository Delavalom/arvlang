package parser

import (
	"fmt"
	"strings"

	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/lexer"
	"github.com/delavalom/arvlang/arv/token"
)

// parseStringLiteral parses a string literal. One holding ${ is
// interpolated (parseInterpolated); any other means what it always did.
func (p *Parser) parseStringLiteral() ast.Expression {
	tok := p.curToken
	if !strings.Contains(tok.Literal, "${") {
		return &ast.StringLiteral{Token: tok, Value: unescape(tok.Literal)}
	}
	return p.parseInterpolated(tok)
}

// parseInterpolated parses a string literal holding ${...} into the
// concatenation it means, built from nodes that already exist:
//
//	"a ${x} b"   is   "a " + $str(x) + " b"
//
// $str is the str builtin under a name no program can bind
// (ast.StrBuiltin), so each value prints as puts prints it. Empty pieces
// are left out: "${x}" is $str(x). \${ is a literal ${, and a literal
// holding only that kind of ${ stays one string literal. The expression
// ends at the } that balances the ${ (lexer.InterpEnd), and is lexed where
// it sits in the source, so its tokens and errors carry their real
// positions. It may hold string literals ("${join(xs, ", ")}"), but those
// may not interpolate: a ${ in a string inside ${...} is an error, so
// strings nest one level only (bind the inner string with let first).
func (p *Parser) parseInterpolated(tok token.Token) ast.Expression {
	if !p.enter() {
		return nil
	}
	defer p.leave()
	s := &spans{src: tok.Literal, line: tok.Line, col: tok.Col + 1}
	var parts []ast.Expression
	var piece strings.Builder
	pieceAt := tok // the first piece sits at the opening quote
	interpolated := false
	flush := func() {
		if piece.Len() > 0 {
			text := piece.String()
			parts = append(parts, &ast.StringLiteral{Token: token.Token{
				Type: token.STRING, Literal: text, Line: pieceAt.Line, Col: pieceAt.Col,
			}, Value: text})
			piece.Reset()
		}
	}
	for s.i < len(s.src) {
		if piece.Len() == 0 && len(parts) > 0 {
			pieceAt = s.at()
		}
		rest := s.src[s.i:]
		switch {
		case len(rest) > 1 && rest[0] == '\\' && escapes[rest[1]] != 0:
			piece.WriteByte(escapes[rest[1]])
			s.skip(2)
		case strings.HasPrefix(rest, `\${`):
			piece.WriteString("${")
			s.skip(3)
		case strings.HasPrefix(rest, "${"):
			flush()
			at := s.at()
			if p.embedded > 0 {
				p.errorAt(at, "a string inside ${...} cannot hold ${...}; bind it with let first")
				return nil
			}
			e := p.parseEmbedded(s, at)
			if e == nil {
				return nil
			}
			parts = append(parts, strCall(at, e))
			interpolated = true
		default:
			piece.WriteByte(rest[0])
			s.skip(1)
		}
	}
	flush()
	if !interpolated {
		return &ast.StringLiteral{Token: tok, Value: parts[0].(*ast.StringLiteral).Value}
	}
	result := parts[0]
	for _, part := range parts[1:] {
		line, col := ast.Pos(part)
		result = &ast.InfixExpression{
			Token:    token.Token{Type: token.PLUS, Literal: "+", Line: line, Col: col},
			Operator: "+", Left: result, Right: part,
		}
	}
	return result
}

// parseEmbedded parses the expression of the ${ at s's position (at), and
// moves s past its closing }. It lexes the expression in place, with this
// parser's own state, so nesting and errors count as anywhere else. It
// returns nil after recording an error.
func (p *Parser) parseEmbedded(s *spans, at token.Token) ast.Expression {
	end := lexer.InterpEnd(s.src, s.i+2)
	if end < 0 {
		p.errorAt(at, "unterminated ${ in string")
		return nil
	}
	s.skip(2)
	src := s.src[s.i:end]
	if strings.TrimSpace(src) == "" {
		p.errorAt(at, "empty ${} in string")
		return nil
	}
	l, cur, peek, errs := p.l, p.curToken, p.peekToken, len(p.errors)
	p.l = lexer.NewAt(src, s.line, s.col)
	p.nextToken()
	p.nextToken()
	p.embedded++
	e := p.parseExpression(LOWEST)
	p.embedded--
	if len(p.errors) == errs && !p.peekTokenIs(token.EOF) {
		p.errorAt(p.peekToken, fmt.Sprintf("expected } to end ${, got %s instead", p.peekToken.Type))
	}
	p.l = l
	if p.tooDeep { // the nesting limit stopped parsing: the tokens stay EOF
		return nil
	}
	p.curToken, p.peekToken = cur, peek
	s.skip(end + 1 - s.i)
	if len(p.errors) > errs {
		return nil
	}
	return e
}

// strCall is $str(e), placed at the ${ that held e.
func strCall(at token.Token, e ast.Expression) ast.Expression {
	at.Type, at.Literal = token.IDENT, ast.StrBuiltin
	fn := &ast.Identifier{Token: at, Value: ast.StrBuiltin}
	at.Type, at.Literal = token.LPAREN, "("
	return &ast.CallExpression{Token: at, Function: fn, Arguments: []ast.Expression{e}}
}

// spans walks the text of a string literal, keeping the source position
// (line and column, as the lexer counts them) of the byte at i.
type spans struct {
	src       string
	i         int
	line, col int
}

func (s *spans) at() token.Token { return token.Token{Line: s.line, Col: s.col} }

func (s *spans) skip(n int) {
	for ; n > 0; n-- {
		if s.src[s.i] == '\n' {
			s.line++
			s.col = 1
		} else {
			s.col++
		}
		s.i++
	}
}

// escapes are the characters a backslash escapes in a string literal
// (Phase 10): \n, \t, \r, \" and \\. \${ is a literal ${ (see
// parseInterpolated). Any other backslash stays as written, so a program
// written before escapes existed means what it meant.
var escapes = [256]byte{'n': '\n', 't': '\t', 'r': '\r', '"': '"', '\\': '\\'}

// unescape is a literal's text with its escapes made characters. It is
// for a literal with no ${ (parseInterpolated handles the rest), so \$
// stays as written.
func unescape(lit string) string {
	i := strings.IndexByte(lit, '\\')
	if i < 0 {
		return lit
	}
	var b strings.Builder
	b.Grow(len(lit))
	b.WriteString(lit[:i])
	for ; i < len(lit); i++ {
		if lit[i] == '\\' && i+1 < len(lit) && escapes[lit[i+1]] != 0 {
			b.WriteByte(escapes[lit[i+1]])
			i++
			continue
		}
		b.WriteByte(lit[i])
	}
	return b.String()
}
