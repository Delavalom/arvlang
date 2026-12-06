package evaluator

import (
	"github.com/delavalom/arvlang/arv/ast"
	"github.com/delavalom/arvlang/arv/value"
)

// evalFor evaluates for x in xs { body }: body once per element, each time
// in a fresh environment enclosing env with x bound, so neither x nor a
// let in the body leaks out and closures capture their own x. The result
// is the array of body values. A continue leaves its element's value out;
// a break stops the loop, and the result is the values so far. An error or
// a return stops the loop and is the result. Only arrays are iterable.
func (in *Interpreter) evalFor(node *ast.ForExpression, env *value.Environment) value.Object {
	iter := in.Eval(node.Iterable, env)
	return in.forEach(node.Var.Value, iter, env, func(loopEnv *value.Environment) value.Object {
		return in.Eval(node.Body, loopEnv)
	})
}

// forEach is the loop of evalFor once the iterable is evaluated (iter):
// body runs in each element's environment, binding name. Compiled code
// (compileFor) shares it.
func (in *Interpreter) forEach(name string, iter value.Object, env *value.Environment, body func(*value.Environment) value.Object) value.Object {
	if abrupt(iter) {
		return iter
	}
	arr, ok := iter.(*value.Array)
	if !ok {
		return newError("for: want ARRAY, got %s", iter.Type())
	}
	// out grows as the loop goes, never sized for the whole iterable up
	// front: that was uncharged, even for a loop that stops at once. Each
	// iteration's charge covers the 16 bytes (and growth) it appends.
	var out []value.Object
	for _, el := range arr.Elements {
		if e := in.charge(envSize + bindingSize); e != nil {
			return e
		}
		loopEnv := value.NewEnclosedEnvironment(env)
		loopEnv.Set(name, el)
		v := body(loopEnv)
		if v == CONTINUE {
			continue
		}
		if v == BREAK {
			break
		}
		if abrupt(v) {
			return v
		}
		out = append(out, v)
	}
	return in.alloc(&value.Array{Elements: out}, arrayElemSize*int64(len(out)))
}

// evalWhile evaluates while (cond) { body }. The body runs in env itself,
// as an if's block does, so a let in it rebinds a name the loop tests:
// let i = 0; while (i < 3) { let i = i + 1 } ends with i == 3.
func (in *Interpreter) evalWhile(node *ast.WhileExpression, env *value.Environment) value.Object {
	return in.whileLoop(func() value.Object { return in.Eval(node.Condition, env) }, func() value.Object { return in.Eval(node.Body, env) })
}

// whileLoop is the loop of evalWhile, given its condition and body; compiled
// code (compileWhile) shares it. As in if, only true counts as true. Its
// value is nil. A continue goes on to the next test, a break ends the
// loop; an error or a return (or a jump out of the condition, which is not
// inside this loop) stops it and is its value. Each turn evaluates the
// condition and the body, so each ticks the steps budget and looks for
// cancellation: steps and timeout_ms end while (true) {}.
func (in *Interpreter) whileLoop(cond, body func() value.Object) value.Object {
	for {
		c := cond()
		if abrupt(c) {
			return c
		}
		if c != TRUE {
			return NIL
		}
		v := body()
		if v == BREAK {
			return NIL
		}
		if v != CONTINUE && abrupt(v) {
			return v
		}
	}
}
