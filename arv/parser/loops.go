package parser

import (
	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/token"
)

// parseForExpression parses for <identifier> in <expression> { <statements> }
// example: for url in urls { spawn check(url) }
func (p *Parser) parseForExpression() ast.Expression {
	exp := &ast.ForExpression{Token: p.curToken}
	if !p.expectPeek(token.IDENT) {
		return nil
	}
	exp.Var = &ast.Identifier{Token: p.curToken, Value: p.curToken.Literal}
	if !p.expectPeek(token.IN) {
		return nil
	}
	if !p.enter() { // like an if condition: one nesting level
		return nil
	}
	p.nextToken()
	exp.Iterable = p.parseExpression(LOWEST)
	p.leave()
	if exp.Iterable == nil {
		return nil
	}
	if !p.expectPeek(token.LBRACE) {
		return nil
	}
	exp.Body = p.parseLoopBody()
	return exp
}

// parseWhileExpression parses while (<expression>) { <statements> }
// example: while (i < 3) { let i = i + 1 }
func (p *Parser) parseWhileExpression() ast.Expression {
	exp := &ast.WhileExpression{Token: p.curToken}
	if !p.expectPeek(token.LPAREN) {
		return nil
	}
	if !p.enter() { // as an if condition: one nesting level
		return nil
	}
	p.nextToken()
	exp.Condition = p.parseExpression(LOWEST)
	p.leave()
	if exp.Condition == nil || !p.expectPeek(token.RPAREN) || !p.expectPeek(token.LBRACE) {
		return nil
	}
	exp.Body = p.parseLoopBody()
	return exp
}

// parseLoopBody parses a for or while body, where break and continue may
// stand. The condition or iterable is not part of it.
func (p *Parser) parseLoopBody() *ast.BlockStatement {
	p.loops++
	defer func() { p.loops-- }()
	return p.parseBlockStatement()
}

// parseJump parses break or continue. It is a parse error outside every
// loop body of the function it is in, so neither ever reaches a function
// call or the top of the program at run time.
func (p *Parser) parseJump() ast.Statement {
	tok := p.curToken
	switch {
	case p.loops == 0 && p.outerLoops > 0:
		p.errorAt(tok, tok.Literal+" cannot leave the function it is in")
	case p.loops == 0:
		p.errorAt(tok, tok.Literal+" outside a loop")
	}
	if p.peekTokenIs(token.SEMICOLON) {
		p.nextToken()
	}
	if tok.Type == token.BREAK {
		return &ast.BreakStatement{Token: tok}
	}
	return &ast.ContinueStatement{Token: tok}
}
