package evaluator

import (
	"strings"

	"github.com/delavalom/arvlang/arv/value"
)

// map, filter and reduce call an Arv function, so applyFunction runs them
// on the interpreter (interpreterBuiltin), as it runs ask and agent: each
// call goes through applyFunction, in the calling task, with its grants
// and budgets, on either engine. They make no effect themselves; a
// callback's effects go through the gate as any call's do (I7).
var (
	mapBuiltin    = interpreterBuiltin("map")
	filterBuiltin = interpreterBuiltin("filter")
	reduceBuiltin = interpreterBuiltin("reduce")
)

func init() {
	builtins["map"] = mapBuiltin
	builtins["filter"] = filterBuiltin
	builtins["reduce"] = reduceBuiltin
}

// higherArgs checks fn's arguments: an ARRAY first, a function (a closure
// or a builtin) last, and want of them in all. want names the types for
// the error.
func higherArgs(fn string, args []value.Object, want ...string) (*value.Array, value.Object, *value.Error) {
	if len(args) != len(want) {
		return nil, nil, newError("%s: want %d arguments, got %d", fn, len(want), len(args))
	}
	arr, ok := args[0].(*value.Array)
	f := args[len(args)-1]
	switch f.(type) {
	case *value.Function, *value.Builtin:
	default:
		ok = false
	}
	if !ok {
		got := make([]string, len(args))
		for i, a := range args {
			got[i] = string(a.Type())
		}
		return nil, nil, newError("%s: want (%s), got (%s)", fn, strings.Join(want, ", "), strings.Join(got, ", "))
	}
	return arr, f, nil
}

// each calls f on every element of arr in order, ticking one step per
// element first, so a steps limit bounds a walk even when f is a builtin
// that evaluates no node. It stops at the first error, from the tick or
// from f, and returns it.
func (in *Interpreter) each(arr *value.Array, call func(i int, el value.Object) value.Object) value.Object {
	for i, el := range arr.Elements {
		if e := in.tick(); e != nil {
			return e
		}
		if v := call(i, el); v != nil {
			return v
		}
	}
	return nil
}

// mapArray is map(xs, f): the array of f(x) for each x of xs, in order.
// The array is charged before f first runs.
func (in *Interpreter) mapArray(args []value.Object) value.Object {
	arr, f, e := higherArgs("map", args, "ARRAY", "FUNCTION")
	if e != nil {
		return e
	}
	if e := in.charge(arrayElemSize * int64(len(arr.Elements))); e != nil {
		return e
	}
	out := make([]value.Object, len(arr.Elements))
	if v := in.each(arr, func(i int, el value.Object) value.Object {
		out[i] = in.applyFunction(f, []value.Object{el})
		if isError(out[i]) {
			return out[i]
		}
		return nil
	}); v != nil {
		return v
	}
	return &value.Array{Elements: out}
}

// filterArray is filter(xs, f): the elements x of xs, in order, for which
// f(x) is true. f must return a BOOLEAN. The most it can keep (every
// element) is charged before f first runs, as lines charges its most.
func (in *Interpreter) filterArray(args []value.Object) value.Object {
	arr, f, e := higherArgs("filter", args, "ARRAY", "FUNCTION")
	if e != nil {
		return e
	}
	if e := in.charge(arrayElemSize * int64(len(arr.Elements))); e != nil {
		return e
	}
	out := make([]value.Object, 0, len(arr.Elements))
	if v := in.each(arr, func(i int, el value.Object) value.Object {
		keep := in.applyFunction(f, []value.Object{el})
		b, ok := keep.(*value.Boolean)
		switch {
		case isError(keep):
			return keep
		case !ok:
			return newError("filter: the function returned %s for element %d, want BOOLEAN", keep.Type(), i)
		case b.Value:
			out = append(out, el)
		}
		return nil
	}); v != nil {
		return v
	}
	return &value.Array{Elements: out}
}

// reduceArray is reduce(xs, init, f): f(acc, x) for each x of xs in turn,
// acc starting as init and then each call's result. It is init for an
// empty xs. It builds nothing of its own.
func (in *Interpreter) reduceArray(args []value.Object) value.Object {
	arr, f, e := higherArgs("reduce", args, "ARRAY", "any", "FUNCTION")
	if e != nil {
		return e
	}
	acc := args[1]
	if v := in.each(arr, func(i int, el value.Object) value.Object {
		acc = in.applyFunction(f, []value.Object{acc, el})
		if isError(acc) {
			return acc
		}
		return nil
	}); v != nil {
		return v
	}
	return acc
}
