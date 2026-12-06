package evaluator

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

// maxRange is the most integers one range makes: 16 Mi, 256 MiB charged.
// alloc_mb refuses a smaller range first; with no alloc limit, this cap is
// what stops range(1099511627776) from asking the host for 16 TiB.
const maxRange = 1 << 24

func init() {
	builtins["keys"] = &value.Builtin{Charging: hashKeys}
	builtins["values"] = &value.Builtin{Charging: hashValues}
	builtins["has"] = &value.Builtin{Fn: has}
	builtins["sort"] = &value.Builtin{Charging: sortBuiltin}
	builtins["range"] = &value.Builtin{Charging: rangeBuiltin}
	builtins["parse_int"] = &value.Builtin{Charging: parseInt}
}

func oneHash(fn string, args []value.Object) (*value.Hash, *value.Error) {
	if len(args) != 1 {
		return nil, newError("%s: want 1 argument, got %d", fn, len(args))
	}
	h, ok := args[0].(*value.Hash)
	if !ok {
		return nil, newError("%s: argument must be HASH, got %s", fn, args[0].Type())
	}
	return h, nil
}

// keys(h) is the array of h's keys and values(h) of its values, both in
// h's order: the order its keys were first set in, as puts and json print
// it (value.Hash.Keys), so every run sees the same order (I7). The
// array is charged before it is built; the keys and values are shared.
func hashKeys(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	return hashColumn("keys", charge, args, func(p value.HashPair) value.Object { return p.Key })
}

func hashValues(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	return hashColumn("values", charge, args, func(p value.HashPair) value.Object { return p.Value })
}

func hashColumn(fn string, charge func(int64) error, args []value.Object, pick func(value.HashPair) value.Object) value.Object {
	h, e := oneHash(fn, args)
	if e != nil {
		return e
	}
	keys := h.Keys()
	if err := charge(arrayElemSize * int64(len(keys))); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	out := make([]value.Object, len(keys))
	for i, k := range keys {
		out[i] = pick(h.Pairs[k])
	}
	return &value.Array{Elements: out}
}

// has(h, k) reports whether h has the key k, even one bound to nil
// (h[k] is nil for both). k must be usable as a hash key.
func has(t *runtime.Task, args ...value.Object) value.Object {
	if len(args) != 2 {
		return newError("has: want 2 arguments, got %d", len(args))
	}
	h, ok := args[0].(*value.Hash)
	if !ok {
		return newError("has: want (HASH, key), got (%s, %s)", args[0].Type(), args[1].Type())
	}
	k, ok := args[1].(value.Hashable)
	if !ok {
		return newError("has: unusable as hash key: %s", args[1].Type())
	}
	_, found := h.Pairs[k.HashKey()]
	return nativeBoolToBooleanObject(found)
}

// sort(xs) is a new array of xs's elements in ascending order. They must
// be all integers or all strings; strings compare by their bytes, so the
// order is the same on every machine. Equal elements keep their order
// (the sort is stable). The new array is charged before it is built.
func sortBuiltin(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	if len(args) != 1 {
		return newError("sort: want 1 argument, got %d", len(args))
	}
	arr, ok := args[0].(*value.Array)
	if !ok {
		return newError("sort: argument must be ARRAY, got %s", args[0].Type())
	}
	for i, el := range arr.Elements {
		first := arr.Elements[0].Type()
		switch {
		case i == 0 && first != value.INTEGER_VAL && first != value.STRING_VAL:
			return newError("sort: element 0 is %s, want INTEGER or STRING", first)
		case el.Type() != first:
			return newError("sort: element %d is %s, but element 0 is %s", i, el.Type(), first)
		}
	}
	if err := charge(arrayElemSize * int64(len(arr.Elements))); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	out := slices.Clone(arr.Elements)
	slices.SortStableFunc(out, func(a, b value.Object) int {
		if x, ok := a.(*value.Integer); ok {
			return cmp.Compare(x.Value, b.(*value.Integer).Value)
		}
		return strings.Compare(a.(*value.String).Value, b.(*value.String).Value)
	})
	return &value.Array{Elements: out}
}

// range(n) is [0, 1, ..., n-1] and range(a, b) is [a, a+1, ..., b-1];
// either is empty when the end is not past the start. Its size is known
// from its arguments, so it is charged before it is built, 16 bytes per
// integer, and it makes at most maxRange integers.
func rangeBuiltin(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	if len(args) != 1 && len(args) != 2 {
		return newError("range: want 1 or 2 arguments, got %d", len(args))
	}
	ints := make([]int64, len(args))
	for i, a := range args {
		n, ok := a.(*value.Integer)
		if !ok {
			types := make([]string, len(args))
			for j, a := range args {
				types[j] = string(a.Type())
			}
			return newError("range: want INTEGER arguments, got (%s)", strings.Join(types, ", "))
		}
		ints[i] = n.Value
	}
	start, end := int64(0), ints[0]
	if len(ints) == 2 {
		start, end = ints[0], ints[1]
	}
	if end <= start {
		return &value.Array{Elements: []value.Object{}}
	}
	n := uint64(end) - uint64(start) // end > start, so this is their exact distance
	if n > maxRange {
		return newError("range: %d integers is more than the most one range makes, %d", n, maxRange)
	}
	if err := charge(arrayElemSize * int64(n)); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	out := make([]value.Object, n)
	for i := range out {
		out[i] = value.Int(start + int64(i))
	}
	return &value.Array{Elements: out}
}

// parse_int(s) is the integer s writes in decimal: an optional + or -,
// then one or more ASCII digits, and nothing else (no spaces, no
// underscores, no 0x). It must be in the 64-bit range. Anything else is a
// runtime error that match can catch, quoting s (clipped).
func parseInt(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	s, e := oneString("parse_int", args)
	if e != nil {
		return e
	}
	n, err := strconv.ParseInt(s, 10, 64)
	switch {
	case errors.Is(err, strconv.ErrRange):
		return newError("parse_int: %s is out of the integer range", quoteClipped(s))
	case err != nil:
		return newError("parse_int: %s is not a decimal integer", quoteClipped(s))
	}
	return value.Int(n)
}
