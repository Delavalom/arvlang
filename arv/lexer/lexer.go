package lexer

import (
	"strings"

	"github.com/delavalom/arvlang/arv/token"
)

type Lexer struct {
	input        string
	position     int  // current position in input (points to current char)
	readPosition int  // current reading position in input (after current char)
	ch           byte // current char under examination
	line, col    int  // where ch is: line from 1, column in bytes from 1
	// openInterp is set once a string's ${ never closed: every later
	// string ends at its first quote, as before Phase 10 (see readString).
	openInterp bool
}

func New(input string) *Lexer { return NewAt(input, 1, 1) }

// NewAt is New for input that starts at line:col of a larger source, so
// every token carries its position in that source. The parser lexes the
// expression inside each ${...} of a string literal this way.
func NewAt(input string, line, col int) *Lexer {
	l := &Lexer{input: input, line: line, col: col - 1}
	l.readChar()
	return l
}

func (l *Lexer) readChar() {
	if l.ch == '\n' { // leaving a newline: ch moves to the next line
		l.line++
		l.col = 0
	}
	l.col++
	if l.readPosition >= len(l.input) {
		l.ch = 0
	} else {
		l.ch = l.input[l.readPosition]
	}
	l.position = l.readPosition
	l.readPosition += 1
}

func (l *Lexer) skipWhitespace() {
	for l.ch == ' ' || l.ch == '\t' || l.ch == '\n' || l.ch == '\r' {
		l.readChar()
	}
}

func (l *Lexer) readIdentifier() string {
	position := l.position
	for isLetter(l.ch) || isDigit(l.ch) {
		l.readChar()
	}
	return l.input[position:l.position]
}

func isLetter(ch byte) bool {
	return 'a' <= ch && ch <= 'z' || 'A' <= ch && ch <= 'Z' || ch == '_'
}

var keywords = map[string]token.TokenType{
	"fn":       token.FUNCTION,
	"let":      token.LET,
	"true":     token.TRUE,
	"false":    token.FALSE,
	"if":       token.IF,
	"else":     token.ELSE,
	"return":   token.RETURN,
	"spawn":    token.SPAWN,
	"with":     token.WITH,
	"await":    token.AWAIT,
	"scope":    token.SCOPE,
	"for":      token.FOR,
	"in":       token.IN,
	"match":    token.MATCH,
	"while":    token.WHILE,
	"break":    token.BREAK,
	"continue": token.CONTINUE,
}

func LookupIdent(ident string) token.TokenType {
	if tok, ok := keywords[ident]; ok {
		return tok
	}
	return token.IDENT
}

func (l *Lexer) readNumber() string {
	position := l.position
	for isDigit(l.ch) {
		l.readChar()
	}
	return l.input[position:l.position]
}

func isDigit(ch byte) bool {
	return '0' <= ch && ch <= '9'
}

// readString reads a string literal; l.ch is its opening quote. It ends
// at the quote that follows the } closing each ${ in it, so an expression
// in ${...} may hold string literals: "${join(xs, ", ")}" is one token.
// \${ is a literal ${, as the parser reads it. If a ${ never closes, the
// string ends at its first quote, as it did before Phase 10, and the
// parser reports the open ${. From then on every string ends at its first
// quote: one scan to the end of the input per string would make lexing
// quadratic, and the program has a parse error anyway.
func (l *Lexer) readString() string {
	position := l.position + 1
	end := -1
	if !l.openInterp {
		if end = stringEnd(l.input, position); end < 0 {
			l.openInterp = true
		}
	}
	for {
		l.readChar()
		if l.ch == 0 || (l.ch == '"' && (end < 0 || l.position == end)) {
			break
		}
	}
	return l.input[position:l.position]
}

// stringEnd is the index of the quote that ends the string whose text
// starts at s[from], or -1 if no quote does: the input ends (or reaches a
// NUL, which ends it for the lexer), or a ${ never closes.
// \\ and \" are one unit each, so \" does not end the string and
// "a\\" ends at its last quote.
func stringEnd(s string, from int) int {
	for i := from; i < len(s); {
		switch {
		case s[i] == '"':
			return i
		case s[i] == 0:
			return -1
		case strings.HasPrefix(s[i:], `\\`), strings.HasPrefix(s[i:], `\"`):
			i += 2 // an escaped backslash or quote (Phase 10)
		case strings.HasPrefix(s[i:], `\${`):
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			j := InterpEnd(s, i+2)
			if j < 0 {
				return -1
			}
			i = j + 1
		default:
			i++
		}
	}
	return -1
}

// InterpEnd is the index in s of the } that closes a ${ whose expression
// starts at s[from], or -1 if none does. Braces count as the lexer reads
// the expression: a string literal in it runs to its next quote and a //
// comment to the end of its line, and the braces in either do not count.
// A NUL byte ends the input. An inner string ends at its first quote: it
// may not hold a ${ of its own (the parser refuses one), so in a valid
// program that is where the lexer ends it too.
func InterpEnd(s string, from int) int {
	depth := 1
	for j := from; j < len(s); j++ {
		switch s[j] {
		case 0:
			return -1
		case '"':
			k := strings.IndexAny(s[j+1:], "\"\x00")
			if k < 0 || s[j+1+k] == 0 {
				return -1
			}
			j += 1 + k
		case '/':
			if j+1 < len(s) && s[j+1] == '/' {
				for j < len(s) && s[j] != '\n' {
					if s[j] == 0 {
						return -1
					}
					j++
				}
			}
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return j
			}
		}
	}
	return -1
}

func (l *Lexer) peekChar() byte {
	if l.readPosition >= len(l.input) {
		return 0
	} else {
		return l.input[l.readPosition]
	}
}

// skipComment skips a // comment up to (not including) the newline.
func (l *Lexer) skipComment() {
	for l.ch != '\n' && l.ch != 0 {
		l.readChar()
	}
}

func (l *Lexer) NextToken() token.Token {
	l.skipWhitespace()
	for l.ch == '/' && l.peekChar() == '/' {
		l.skipComment()
		l.skipWhitespace()
	}

	line, col := l.line, l.col
	tok := l.lex()
	tok.Line, tok.Col = line, col
	return tok
}

// lex reads the token starting at the current character.
func (l *Lexer) lex() token.Token {
	var tok token.Token
	switch l.ch {
	case '=':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok = token.Token{Type: token.EQ, Literal: string(ch) + string(l.ch)}
		} else if l.peekChar() == '>' {
			l.readChar()
			tok = token.Token{Type: token.ARROW, Literal: "=>"}
		} else {
			tok = newToken(token.ASSIGN, l.ch)
		}
	case '!':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok = token.Token{Type: token.NOT_EQ, Literal: string(ch) + string(l.ch)}
		} else {
			tok = newToken(token.BANG, l.ch)
		}

	case ';':
		tok = newToken(token.SEMICOLON, l.ch)
	case '(':
		tok = newToken(token.LPAREN, l.ch)
	case ')':
		tok = newToken(token.RPAREN, l.ch)
	case ',':
		tok = newToken(token.COMMA, l.ch)
	case '+':
		tok = newToken(token.PLUS, l.ch)
	case '-':
		tok = newToken(token.MINUS, l.ch)
	case '*':
		tok = newToken(token.ASTERISK, l.ch)
	case '/':
		tok = newToken(token.SLASH, l.ch)
	case '{':
		tok = newToken(token.LBRACE, l.ch)
	case '}':
		tok = newToken(token.RBRACE, l.ch)
	case '[':
		tok = newToken(token.LBRACKET, l.ch)
	case ']':
		tok = newToken(token.RBRACKET, l.ch)
	case '<':
		tok = l.pair('=', token.LT_EQ, token.LT)
	case '>':
		tok = l.pair('=', token.GT_EQ, token.GT)
	case '&':
		tok = l.pair('&', token.AND, token.ILLEGAL)
	case '|':
		tok = l.pair('|', token.OR, token.ILLEGAL)
	case '.':
		tok = newToken(token.DOT, l.ch)
	case ':':
		tok = newToken(token.COLON, l.ch)
	case '"':
		tok.Type = token.STRING
		tok.Literal = l.readString()
		if l.ch == 0 { // unterminated: the string ran to the end of the input
			return tok
		}
	case 0:
		// The end of the input, or a NUL byte, which ends it too. EOF does
		// not read on, so every later call returns EOF at the same place.
		tok.Literal = ""
		tok.Type = token.EOF
		return tok
	default:
		if isLetter(l.ch) {
			tok.Literal = l.readIdentifier()
			tok.Type = LookupIdent(tok.Literal)
			return tok
		} else if isDigit(l.ch) {
			tok.Type = token.INT
			tok.Literal = l.readNumber()
			return tok
		} else {
			tok = newToken(token.ILLEGAL, l.ch)
		}
	}
	l.readChar()
	return tok
}

// pair is the two-byte token two when the next byte is next (it reads
// that byte), else the one-byte token one.
func (l *Lexer) pair(next byte, two, one token.TokenType) token.Token {
	if l.peekChar() != next {
		return newToken(one, l.ch)
	}
	first := l.ch
	l.readChar()
	return token.Token{Type: two, Literal: string(first) + string(l.ch)}
}

func newToken(tokenType token.TokenType, ch byte) token.Token {
	return token.Token{Type: tokenType, Literal: string(ch)}
}
