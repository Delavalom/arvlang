package parser

import (
	"fmt"
	"strconv"

	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/token"
)

// parseExpressionStatement parses an expression statement
// either a let statement, a return statement or an expression statement
// <expression>;
// example: 5 + 5;
func (p *Parser) parseStatement() ast.Statement {
	switch p.curToken.Type {
	case token.LET:
		return p.parseLetStatement()
	case token.RETURN:
		return p.parseReturnStatement()
	case token.BREAK, token.CONTINUE:
		return p.parseJump()
	default:
		return p.parseExpressionStatement()
	}
}

// parseLetStatement parses a let statement
// let <identifier> = <expression>;
// example: let x = 5;
func (p *Parser) parseLetStatement() *ast.LetStatement {
	stmt := &ast.LetStatement{Token: p.curToken}

	if !p.expectPeek(token.IDENT) {
		return nil
	}

	stmt.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Literal}

	if !p.expectPeek(token.ASSIGN) {
		return nil
	}

	p.nextToken()

	stmt.Value = p.parseExpression(LOWEST)

	if p.peekTokenIs(token.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

// parseReturnStatement parses a return statement
// return <expression>;
// example: return 5;
func (p *Parser) parseReturnStatement() *ast.ReturnStatement {
	stmt := &ast.ReturnStatement{Token: p.curToken}

	p.nextToken()

	stmt.ReturnValue = p.parseExpression(LOWEST)

	if p.peekTokenIs(token.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

// parseExpressionStatement parses an expression statement
// <expression>;
// example: 5 + 5;
func (p *Parser) parseExpressionStatement() *ast.ExpressionStatement {
	stmt := &ast.ExpressionStatement{Token: p.curToken}

	stmt.Expression = p.parseExpression(LOWEST)

	if p.peekTokenIs(token.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

// parseExpression parses an expression
// <expression>
// example: 3 / 5
//
// Infix operators add no nesting (see MaxNesting). Each call or index
// applied in the loop is one level until this expression ends, since a
// chain of them nests the AST that deep.
func (p *Parser) parseExpression(precedence int) ast.Expression {
	saved := p.depth
	defer func() { p.depth = saved }()
	prefix := p.prefixParseFns[p.curToken.Type]
	if prefix == nil {
		p.noPrefixParseFnError(p.curToken.Type)
		return nil
	}
	leftExp := prefix()

	for !p.peekTokenIs(token.SEMICOLON) && precedence < p.peekPrecedence() {
		infix := p.infixParseFns[p.peekToken.Type]
		if infix == nil {
			return leftExp
		}
		if nests(p.peekToken.Type) && !p.enter() {
			return nil
		}

		p.nextToken()

		leftExp = infix(leftExp)
	}

	return leftExp
}

// nests reports whether the infix operator t nests the AST one level
// deeper on each use, so a chain of it counts toward MaxNesting: a call,
// an index or a field (r.a.b), and && and ||, which become if expressions.
func nests(t token.TokenType) bool {
	switch t {
	case token.LPAREN, token.LBRACKET, token.DOT, token.AND, token.OR:
		return true
	}
	return false
}

func (p *Parser) peekPrecedence() int {
	if p, ok := precedences[p.peekToken.Type]; ok {
		return p
	}

	return LOWEST
}

// parseIdentifier parses an identifier
// <identifier>
// example: foo
func (p *Parser) parseIdentifier() ast.Expression {
	return &ast.Identifier{Token: p.curToken, Value: p.curToken.Literal}
}

// parseIntegerLiteral parses an integer
// <integer>
// example: 5
func (p *Parser) parseIntegerLiteral() ast.Expression {
	lit := &ast.IntegerLiteral{Token: p.curToken}

	value, err := strconv.ParseInt(p.curToken.Literal, 10, 64)
	if err != nil {
		msg := fmt.Sprintf("could not parse %q as integer", p.curToken.Literal)
		p.errorAt(p.curToken, msg)
		return nil
	}

	lit.Value = value

	return lit
}

// parsePrefixExpression parses a prefix expression
// <operator><expression>
// example: -5
func (p *Parser) parsePrefixExpression() ast.Expression {
	expression := &ast.PrefixExpression{
		Token:    p.curToken,
		Operator: p.curToken.Literal,
	}
	if !p.enter() {
		return nil
	}
	defer p.leave()

	p.nextToken()

	expression.Right = p.parseExpression(PREFIX)

	return expression
}

func (p *Parser) curPrecedence() int {
	if p, ok := precedences[p.curToken.Type]; ok {
		return p
	}

	return LOWEST
}

// parseInfixExpression parses an infix expression
// <expression> <operator> <expression>
// example: 5 + 5
func (p *Parser) parseInfixExpression(left ast.Expression) ast.Expression {
	expression := &ast.InfixExpression{
		Token:    p.curToken,
		Operator: p.curToken.Literal,
		Left:     left,
	}

	precedence := p.curPrecedence()
	p.nextToken()
	expression.Right = p.parseExpression(precedence)

	return expression
}

// parseBoolean parses a boolean expression
// true or false
// example: true
func (p *Parser) parseBoolean() ast.Expression {
	return &ast.Boolean{Token: p.curToken, Value: p.curTokenIs(token.TRUE)}
}

// parseGroupedExpression parses an expression between parentheses
// ( <expression> ) example: (5 + 5)
func (p *Parser) parseGroupedExpression() ast.Expression {
	if !p.enter() {
		return nil
	}
	defer p.leave()
	p.nextToken()

	exp := p.parseExpression(LOWEST)

	if !p.expectPeek(token.RPAREN) {
		return nil
	}

	return exp
}

// parseIfExpression parses an if expression
// if <expression> { <block statement> } else { <block statement> }
// exapmle: if x < y { return x; } else { return y; }
func (p *Parser) parseIfExpression() ast.Expression {
	expression := &ast.IfExpression{Token: p.curToken}

	if !p.expectPeek(token.LPAREN) {
		return nil
	}

	if !p.enter() {
		return nil
	}
	p.nextToken()
	expression.Condition = p.parseExpression(LOWEST)
	p.leave()

	if !p.expectPeek(token.RPAREN) {
		return nil
	}

	if !p.expectPeek(token.LBRACE) {
		return nil
	}

	expression.Consequence = p.parseBlockStatement()

	if p.peekTokenIs(token.ELSE) {
		p.nextToken()

		if p.peekTokenIs(token.IF) {
			expression.Alternative = p.parseElseIf()
			if expression.Alternative == nil {
				return nil
			}
			return expression
		}

		if !p.expectPeek(token.LBRACE) {
			return nil
		}

		expression.Alternative = p.parseBlockStatement()
	}

	return expression
}

// parseElseIf parses the if after an else (the current token) as the
// block it means: else if (c) { ... } is else { if (c) { ... } }. The
// block and its statement sit at the second if, so the tree, its size and
// its positions are those of the hand-written form. The block is one
// nesting level, as a written one is, so a chain of else ifs counts once
// per link toward MaxNesting.
func (p *Parser) parseElseIf() *ast.BlockStatement {
	if !p.enter() {
		return nil
	}
	defer p.leave()
	p.nextToken()
	at := p.curToken
	nested := p.parseIfExpression()
	if nested == nil {
		return nil
	}
	return &ast.BlockStatement{Token: at, Statements: []ast.Statement{
		&ast.ExpressionStatement{Token: at, Expression: nested},
	}}
}

// parseBlockStatement parses everything between { and }
// { <statement>; <statement>; ...; }
// example: { let x = 5; let y = 10; }
func (p *Parser) parseBlockStatement() *ast.BlockStatement {
	block := &ast.BlockStatement{Token: p.curToken}
	block.Statements = []ast.Statement{}
	if !p.enter() {
		return block
	}
	defer p.leave()

	p.nextToken()

	for !p.curTokenIs(token.RBRACE) && !p.curTokenIs(token.EOF) {
		stmt := p.parseStatement()
		block.Statements = append(block.Statements, stmt)
		p.nextToken()
	}
	if p.curTokenIs(token.EOF) { // the input ended inside the block
		// Once: the blocks around this one end at the same place.
		msg := fmt.Sprintf("expected next token to be }, got EOF instead (at %d:%d)", p.curToken.Line, p.curToken.Col)
		if n := len(p.errors); n == 0 || p.errors[n-1] != msg {
			p.addError(msg)
		}
	}

	return block
}

// parseFunctionLiteral parsers a function
// fn <ident>or<(<ident>,<ident>,...>) { <block statement> }
// example: fn(x, y) { return x + y; }
func (p *Parser) parseFunctionLiteral() ast.Expression {
	lit := &ast.FunctionLiteral{Token: p.curToken}

	if !p.expectPeek(token.LPAREN) {
		return nil
	}

	lit.Parameters = p.parseFunctionParameters()

	if !p.expectPeek(token.LBRACE) {
		return nil
	}

	// A function body starts with no loop around it: break and continue
	// never leave a function.
	loops, outer := p.loops, p.outerLoops
	p.loops, p.outerLoops = 0, outer+loops
	lit.Body = p.parseBlockStatement()
	p.loops, p.outerLoops = loops, outer

	return lit
}

func (p *Parser) parseFunctionParameters() []*ast.Identifier {
	identifiers := []*ast.Identifier{}

	if p.peekTokenIs(token.RPAREN) {
		p.nextToken()
		return identifiers
	}

	p.nextToken()

	ident := &ast.Identifier{Token: p.curToken, Value: p.curToken.Literal}
	identifiers = append(identifiers, ident)

	for p.peekTokenIs(token.COMMA) {
		p.nextToken()
		p.nextToken()
		ident := &ast.Identifier{Token: p.curToken, Value: p.curToken.Literal}
		identifiers = append(identifiers, ident)
	}

	if !p.expectPeek(token.RPAREN) {
		return nil
	}

	return identifiers
}

// parseCallExpression parses a function call
// <identifier>(<expression>, <expression>, ...)
// example: add(1, 2)
func (p *Parser) parseCallExpression(function ast.Expression) ast.Expression {
	exp := &ast.CallExpression{Token: p.curToken, Function: function}
	exp.Arguments = p.parseExpressionList(token.RPAREN)
	return exp
}

// parseArrayLiteral parses an array
// [<expression>, <expression>, ...]
// example: [1, 2, 3]
func (p *Parser) parseExpressionList(end token.TokenType) []ast.Expression {
	list := []ast.Expression{}

	if p.peekTokenIs(end) {
		p.nextToken()
		return list
	}

	p.nextToken()
	list = append(list, p.parseExpression(LOWEST))

	for p.peekTokenIs(token.COMMA) {
		p.nextToken()
		p.nextToken()
		list = append(list, p.parseExpression(LOWEST))
	}

	if !p.expectPeek(end) {
		return nil
	}

	return list
}

// parseArrayLiteral parses an array
// [<expression>, <expression>, ...]
// example: [1, 2, 3]
func (p *Parser) parseArrayLiteral() ast.Expression {
	array := &ast.ArrayLiteral{Token: p.curToken}
	if !p.enter() {
		return nil
	}
	defer p.leave()

	array.Elements = p.parseExpressionList(token.RBRACKET)

	return array
}

// parseIndexExpression parses an index expression
// <expression>[<expression>]
// example: array[1] or hash["key"] or string[0]
func (p *Parser) parseIndexExpression(left ast.Expression) ast.Expression {
	exp := &ast.IndexExpression{Token: p.curToken, Left: left}

	p.nextToken()
	exp.Index = p.parseExpression(LOWEST)

	if !p.expectPeek(token.RBRACKET) {
		return nil
	}

	return exp
}

// parseHashLiteral parses a hash
// { <expression>: <expression>, <expression>: <expression>, ... }
// example: { "key": "value", "key2": "value2" }
func (p *Parser) parseHashLiteral() ast.Expression {
	hash := &ast.HashLiteral{Token: p.curToken}
	hash.Pairs = make(map[ast.Expression]ast.Expression)
	if !p.enter() {
		return nil
	}
	defer p.leave()

	for !p.peekTokenIs(token.RBRACE) {
		p.nextToken()
		key := p.parseExpression(LOWEST)

		if !p.expectPeek(token.COLON) {
			return nil
		}

		p.nextToken()
		value := p.parseExpression(LOWEST)

		hash.Pairs[key] = value
		hash.Keys = append(hash.Keys, key)

		if !p.peekTokenIs(token.RBRACE) && !p.expectPeek(token.COMMA) {
			return nil
		}
	}

	if !p.expectPeek(token.RBRACE) {
		return nil
	}

	return hash
}
