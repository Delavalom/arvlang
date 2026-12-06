package evaluator

import (
	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/value"
)

// compileFor is evalFor: the loop itself is forEach, shared.
func (cc *compiler) compileFor(node *ast.ForExpression) runFunc {
	iter, body, name := cc.compile(node.Iterable), cc.compile(node.Body), node.Var.Value
	return func(in *Interpreter, env *value.Environment) value.Object {
		return in.forEach(name, in.exec(iter, env), env, func(loopEnv *value.Environment) value.Object {
			return in.exec(body, loopEnv)
		})
	}
}

// compileWhile is evalWhile: the loop itself is whileLoop, shared.
func (cc *compiler) compileWhile(node *ast.WhileExpression) runFunc {
	cond, body := cc.compile(node.Condition), cc.compile(node.Body)
	return func(in *Interpreter, env *value.Environment) value.Object {
		return in.whileLoop(func() value.Object { return in.exec(cond, env) }, func() value.Object { return in.exec(body, env) })
	}
}

// compileMatch is evalMatch: the choice of arm is matchArm, shared.
func (cc *compiler) compileMatch(node *ast.MatchExpression) runFunc {
	subject, ok, err := cc.compile(node.Subject), cc.compile(node.Ok), cc.compile(node.Err)
	return func(in *Interpreter, env *value.Environment) value.Object {
		body, armEnv, done := in.matchArm(node, env, in.exec(subject, env))
		if done != nil {
			return done
		}
		if body == node.Ok {
			return in.exec(ok, armEnv)
		}
		return in.exec(err, armEnv)
	}
}

// compileScope is evalScope: the scope itself is openScope, shared; its
// options run on the tree-walker (once per scope, not per node).
func (cc *compiler) compileScope(node *ast.ScopeExpression) runFunc {
	body := cc.compileBlockRun(node.Body)
	return func(in *Interpreter, env *value.Environment) value.Object {
		return in.openScope(node, env, func() value.Object { return body(in, env) })
	}
}
