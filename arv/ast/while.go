package ast

import "github.com/delavalom/arvlang/arv/token"

// WhileExpression is while (cond) { body }: body runs, in the enclosing
// environment as an if's block does, as long as cond is true. Its value
// is nil.
type WhileExpression struct {
	Token     token.Token // the 'while' token
	Condition Expression
	Body      *BlockStatement
}

func (we *WhileExpression) expressionNode()      {}
func (we *WhileExpression) TokenLiteral() string { return we.Token.Literal }
func (we *WhileExpression) String() string {
	return "while (" + we.Condition.String() + ") { " + we.Body.String() + " }"
}

// BreakStatement is break: it leaves the innermost loop (for or while)
// of the function it is in.
type BreakStatement struct {
	Token token.Token // the 'break' token
}

func (bs *BreakStatement) statementNode()       {}
func (bs *BreakStatement) TokenLiteral() string { return bs.Token.Literal }
func (bs *BreakStatement) String() string       { return bs.Token.Literal }

// ContinueStatement is continue: it ends this run of the innermost loop's
// body and goes on with the next one.
type ContinueStatement struct {
	Token token.Token // the 'continue' token
}

func (cs *ContinueStatement) statementNode()       {}
func (cs *ContinueStatement) TokenLiteral() string { return cs.Token.Literal }
func (cs *ContinueStatement) String() string       { return cs.Token.Literal }
