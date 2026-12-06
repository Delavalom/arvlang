package parser

import (
	"fmt"

	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/lexer"
	"github.com/delavalom/arvlang/arv/token"
)

const (
	_ int = iota
	LOWEST
	LOGOR       // ||
	LOGAND      // &&
	EQUALS      // ==
	LESSGREATER // > < >= <=
	SUMMINUS    // +
	PRODUCT     // *
	PREFIX      // -X or !X
	CALL        // myFunction(X)
	INDEX       // array[index]
)

var precedences = map[token.TokenType]int{
	token.EQ:       EQUALS,
	token.NOT_EQ:   EQUALS,
	token.LT:       LESSGREATER,
	token.GT:       LESSGREATER,
	token.LT_EQ:    LESSGREATER,
	token.GT_EQ:    LESSGREATER,
	token.AND:      LOGAND,
	token.OR:       LOGOR,
	token.DOT:      INDEX,
	token.PLUS:     SUMMINUS,
	token.MINUS:    SUMMINUS,
	token.SLASH:    PRODUCT,
	token.ASTERISK: PRODUCT,
	token.LPAREN:   CALL,
	token.LBRACKET: INDEX,
}

type (
	prefixParseFn func() ast.Expression
	infixParseFn  func(ast.Expression) ast.Expression
)

// MaxNesting bounds syntactic nesting. One level each: an array, a
// parenthesised expression, a call's or an index's brackets, a block (if,
// fn, scope bodies), an if condition, a hash literal, and a prefix
// operator (-, !, await, spawn). Each of these makes the parser recurse
// and the AST (so the evaluator) one level deeper; a chain of calls,
// indexes or fields, f()()(), a[0][0] or r.a.b, counts once per link for
// the same reason. So does each && and ||: the parser makes each an if
// expression, nested in the next one's condition. A string literal
// holding ${...} counts once (see parseInterpolated).
// A left-associative infix chain, 1 + 2 + 3, adds no depth: the evaluator
// walks it without recursing per operator. Past the limit parsing stops
// with one error instead of a fatal Go stack overflow.
const MaxNesting = 10_000

type Parser struct {
	l       *lexer.Lexer
	errors  []string
	depth   int  // current expression nesting, see MaxNesting
	tooDeep bool // MaxNesting was exceeded: the rest of the input is skipped

	// loops counts the loop bodies (for, while) around the current point
	// in the current function; outerLoops those outside it. break and
	// continue need loops > 0 (see parseJump).
	loops, outerLoops int
	// embedded counts the ${...} expressions being parsed: a string
	// literal in one may not hold a ${ of its own (parseInterpolated).
	embedded int

	curToken  token.Token
	peekToken token.Token

	prefixParseFns map[token.TokenType]prefixParseFn
	infixParseFns  map[token.TokenType]infixParseFn
}

func New(l *lexer.Lexer) *Parser {
	p := &Parser{
		l:      l,
		errors: []string{},
	}

	p.prefixParseFns = make(map[token.TokenType]prefixParseFn)
	p.registerPrefix(token.IDENT, p.parseIdentifier)
	p.registerPrefix(token.INT, p.parseIntegerLiteral)
	p.registerPrefix(token.STRING, p.parseStringLiteral)
	p.registerPrefix(token.BANG, p.parsePrefixExpression)
	p.registerPrefix(token.MINUS, p.parsePrefixExpression)
	p.registerPrefix(token.TRUE, p.parseBoolean)
	p.registerPrefix(token.FALSE, p.parseBoolean)
	p.registerPrefix(token.LPAREN, p.parseGroupedExpression)
	p.registerPrefix(token.IF, p.parseIfExpression)
	p.registerPrefix(token.FUNCTION, p.parseFunctionLiteral)
	p.registerPrefix(token.LBRACKET, p.parseArrayLiteral)
	p.registerPrefix(token.LBRACE, p.parseHashLiteral)
	p.registerPrefix(token.SPAWN, p.parseSpawnExpression)
	p.registerPrefix(token.AWAIT, p.parseAwaitExpression)
	p.registerPrefix(token.SCOPE, p.parseScopeExpression)
	p.registerPrefix(token.FOR, p.parseForExpression)
	p.registerPrefix(token.MATCH, p.parseMatchExpression)
	p.registerPrefix(token.WHILE, p.parseWhileExpression)

	p.infixParseFns = make(map[token.TokenType]infixParseFn)
	p.registerInfix(token.PLUS, p.parseInfixExpression)
	p.registerInfix(token.MINUS, p.parseInfixExpression)
	p.registerInfix(token.SLASH, p.parseInfixExpression)
	p.registerInfix(token.ASTERISK, p.parseInfixExpression)
	p.registerInfix(token.EQ, p.parseInfixExpression)
	p.registerInfix(token.NOT_EQ, p.parseInfixExpression)
	p.registerInfix(token.LT, p.parseInfixExpression)
	p.registerInfix(token.GT, p.parseInfixExpression)
	p.registerInfix(token.LT_EQ, p.parseInfixExpression)
	p.registerInfix(token.GT_EQ, p.parseInfixExpression)
	p.registerInfix(token.AND, p.parseLogicalExpression)
	p.registerInfix(token.OR, p.parseLogicalExpression)
	p.registerInfix(token.DOT, p.parseFieldExpression)

	p.registerInfix(token.LPAREN, p.parseCallExpression)
	p.registerInfix(token.LBRACKET, p.parseIndexExpression)

	// Read two tokens, so curToken and peekToken are both set
	p.nextToken()
	p.nextToken()

	return p
}

func (p *Parser) nextToken() {
	if p.tooDeep {
		return // cur and peek stay EOF, so every parse loop unwinds
	}
	p.curToken = p.peekToken
	p.peekToken = p.l.NextToken()
}

// enter adds one nesting level; the caller calls leave when the nested
// construct ends (or, for call and index chains, when the expression
// ends). Past MaxNesting it records the single nesting error, jumps to EOF
// and returns false.
func (p *Parser) enter() bool {
	p.depth++
	if p.depth <= MaxNesting {
		return true
	}
	if !p.tooDeep {
		p.errors = append(p.errors, fmt.Sprintf("nesting deeper than %d levels", MaxNesting))
		p.tooDeep = true
		eof := token.Token{Type: token.EOF}
		p.curToken, p.peekToken = eof, eof
	}
	return false
}

func (p *Parser) leave() { p.depth-- }

// addError records a parse error, unless parsing was already stopped by
// the nesting limit (unwinding would otherwise add one error per level).
func (p *Parser) addError(msg string) {
	if !p.tooDeep {
		p.errors = append(p.errors, msg)
	}
}

func (p *Parser) curTokenIs(t token.TokenType) bool {
	return p.curToken.Type == t
}

func (p *Parser) peekTokenIs(t token.TokenType) bool {
	return p.peekToken.Type == t
}

func (p *Parser) expectPeek(t token.TokenType) bool {
	if p.peekTokenIs(t) {
		p.nextToken()
		return true
	} else {
		p.peekError(t)
		return false
	}
}

func (p *Parser) Errors() []string {
	return p.errors
}

// errorAt records msg with the position of tok: "msg (at line:col)".
func (p *Parser) errorAt(tok token.Token, msg string) {
	p.addError(fmt.Sprintf("%s (at %d:%d)", msg, tok.Line, tok.Col))
}

func (p *Parser) peekError(t token.TokenType) {
	msg := fmt.Sprintf("expected next token to be %s, got %s instead",
		t, p.peekToken.Type)
	p.errorAt(p.peekToken, msg)
}

func (p *Parser) noPrefixParseFnError(t token.TokenType) {
	msg := fmt.Sprintf("no prefix parse function for %s found", t)
	p.errorAt(p.curToken, msg)
}

func (p *Parser) ParseProgram() *ast.Program {
	program := &ast.Program{}
	program.Statements = []ast.Statement{}

	for !p.curTokenIs(token.EOF) {
		stmt := p.parseStatement()
		program.Statements = append(program.Statements, stmt)
		p.nextToken()
	}
	program.Nodes = ast.Size(program)

	return program
}

func (p *Parser) registerPrefix(tokenType token.TokenType, fn prefixParseFn) {
	p.prefixParseFns[tokenType] = fn
}

func (p *Parser) registerInfix(tokenType token.TokenType, fn infixParseFn) {
	p.infixParseFns[tokenType] = fn
}
