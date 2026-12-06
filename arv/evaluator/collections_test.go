package evaluator

import (
	"context"
	"io"
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

func TestCollectionBuiltins(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		// keys and values follow the hash's order (I7): the order its
		// keys were first set, as puts and json print it.
		{`keys({"z": 1, "a": 2, "m": 3})`, `[z, a, m]`},
		{`values({"z": 1, "a": 2, "m": 3})`, `[1, 2, 3]`},
		{`keys({})`, `[]`},
		{`values({1: "x", true: "y"})`, `[x, y]`},
		{`has({"a": parse_json("null")}, "a")`, `true`},
		{`has({"a": 1}, "b")`, `false`},
		{`has({1: 1}, 1)`, `true`},
		{`has({true: 1}, false)`, `false`},
		{`sort([3, 1, 2])`, `[1, 2, 3]`},
		{`sort([-5, 9, 0, -5])`, `[-5, -5, 0, 9]`},
		{`sort(["b", "a", "B", ""])`, `[, B, a, b]`},
		{`sort([])`, `[]`},
		{`let xs = [2, 1]; let ys = sort(xs); [xs, ys]`, `[[2, 1], [1, 2]]`},
		{`range(4)`, `[0, 1, 2, 3]`},
		{`range(0)`, `[]`},
		{`range(-3)`, `[]`},
		{`range(2, 5)`, `[2, 3, 4]`},
		{`range(-2, 1)`, `[-2, -1, 0]`},
		{`range(5, 2)`, `[]`},
		{`len(range(1000))`, `1000`},
		{`parse_int("42")`, `42`},
		{`parse_int("-7")`, `-7`},
		{`parse_int("+7")`, `7`},
		{`parse_int("007")`, `7`},
		{`parse_int("9223372036854775807")`, `9223372036854775807`},
		{`parse_int("-9223372036854775808")`, `-9223372036854775808`},
		{`match parse_int("x") { ok(n) => n, err(e) => e.message }`, `parse_int: "x" is not a decimal integer`},
	} {
		if _, got := runOut(t, tc.in); got.Inspect() != tc.want {
			t.Errorf("%s = %s, want %s", tc.in, got.Inspect(), tc.want)
		}
	}
}

// keys of parsed JSON follow the text's order, not sorted order.
func TestKeysFollowParsedOrder(t *testing.T) {
	root := runtime.NewRoot(context.Background(), runtime.NewCapSet(), io.Discard)
	in := New(root)
	env := value.NewEnvironment()
	env.Set("s", &value.String{Value: `{"b": 1, "a": [2], "c": null}`})
	got := in.withScope(frame{runtime.NewScope(root.Ctx), runtime.Root(runtime.Limits{})}, func() value.Object {
		return in.Eval(parse(t, `[keys(parse_json(s)), values(parse_json(s))]`), env)
	})
	if got.Inspect() != "[[b, a, c], [1, [2], nil]]" {
		t.Fatalf("got %s", got.Inspect())
	}
}

// sort is stable: equal strings keep their order. Strings compare by
// bytes, so the order is the same on every machine.
func TestSortIsStableAndByBytes(t *testing.T) {
	a, b := &value.String{Value: "k"}, &value.String{Value: "k"}
	got := sortBuiltin(nil, func(int64) error { return nil }, &value.Array{Elements: []value.Object{b, &value.String{Value: "é"}, a, &value.String{Value: "z"}}})
	arr := got.(*value.Array)
	if arr.Elements[0] != b || arr.Elements[1] != a || arr.Inspect() != "[k, k, z, é]" {
		t.Fatalf("sort = %s, not stable or not by bytes", arr.Inspect())
	}
}

func TestCollectionBuiltinErrors(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`keys([1])`, `keys: argument must be HASH, got ARRAY`},
		{`values()`, `values: want 1 argument, got 0`},
		{`has({}, [1])`, `has: unusable as hash key: ARRAY`},
		{`has([], 1)`, `has: want (HASH, key), got (ARRAY, INTEGER)`},
		{`has({})`, `has: want 2 arguments, got 1`},
		{`sort("ab")`, `sort: argument must be ARRAY, got STRING`},
		{`sort([1, "a"])`, `sort: element 1 is STRING, but element 0 is INTEGER`},
		{`sort(["a", "b", 3])`, `sort: element 2 is INTEGER, but element 0 is STRING`},
		{`sort([true])`, `sort: element 0 is BOOLEAN, want INTEGER or STRING`},
		{`range()`, `range: want 1 or 2 arguments, got 0`},
		{`range(1, 2, 3)`, `range: want 1 or 2 arguments, got 3`},
		{`range("3")`, `range: want INTEGER arguments, got (STRING)`},
		{`range(1, "3")`, `range: want INTEGER arguments, got (INTEGER, STRING)`},
		{`range(1099511627776)`, `range: 1099511627776 integers is more than the most one range makes, 16777216`},
		{`range(-9223372036854775807 - 1, 9223372036854775807)`, `range: 18446744073709551615 integers is more than the most one range makes, 16777216`},
		{`parse_int(5)`, `parse_int: argument must be STRING, got INTEGER`},
		{`parse_int()`, `parse_int: want 1 argument, got 0`},
		{`parse_int("")`, `parse_int: "" is not a decimal integer`},
		{`parse_int(" 1")`, `parse_int: " 1" is not a decimal integer`},
		{`parse_int("1 ")`, `parse_int: "1 " is not a decimal integer`},
		{`parse_int("1_000")`, `parse_int: "1_000" is not a decimal integer`},
		{`parse_int("0x10")`, `parse_int: "0x10" is not a decimal integer`},
		{`parse_int("1.0")`, `parse_int: "1.0" is not a decimal integer`},
		{`parse_int("-")`, `parse_int: "-" is not a decimal integer`},
		{`parse_int("--1")`, `parse_int: "--1" is not a decimal integer`},
		{`parse_int("٣")`, `parse_int: "٣" is not a decimal integer`},
		{`parse_int("9223372036854775808")`, `parse_int: "9223372036854775808" is out of the integer range`},
		{`parse_int("-9223372036854775809")`, `parse_int: "-9223372036854775809" is out of the integer range`},
	} {
		_, got := runOut(t, tc.in)
		if e, ok := got.(*value.Error); !ok || e.Message != tc.want || e.ErrKind() != runtime.KindRuntime {
			t.Errorf("%s = %s, want runtime error %q", tc.in, got.Inspect(), tc.want)
		}
	}
}

// Error text quotes at most clipLen bytes of the input.
func TestParseIntErrorTextIsBounded(t *testing.T) {
	long := make([]byte, 1<<20)
	for i := range long {
		long[i] = '7'
	}
	got := parseInt(nil, func(int64) error { return nil }, &value.String{Value: string(long)})
	if e, ok := got.(*value.Error); !ok || len(e.Message) > 400 {
		t.Fatalf("got %d bytes: %.120s", len(got.Inspect()), got.Inspect())
	}
}

func TestCollectionBuiltinsCharge(t *testing.T) {
	checkCosts(t, []costCase{
		{`let h = {"a": 1, "b": 2}; `, `keys(h)`, 2 * arrayElemSize},
		{`let h = {"a": 1, "b": 2, "c": 3}; `, `values(h)`, 3 * arrayElemSize},
		{`let xs = [3, 2, 1]; `, `sort(xs)`, 3 * arrayElemSize},
		{"", `range(5)`, 5 * arrayElemSize},
		{"", `range(3, 7)`, 4 * arrayElemSize},
		{`let h = {"a": 1}; `, `has(h, "a")`, 0},
		{"", `parse_int("12345")`, 0},
		{"", `range(0)`, 0},
		{`let h = {}; `, `keys(h)`, 0},
	})
}

// I6: range is charged before it is built. Under alloc_mb a huge range
// fails at once, building nothing; a range just under the cap fails on
// the budget, not on host memory.
func TestRangeIsChargedBeforeItIsBuilt(t *testing.T) {
	var got value.Object
	used := heapDuring(func() { got = runCapsIn(t, 1<<20, runtime.NewCapSet(), `range(16777216)`) })
	if e, ok := got.(*value.Error); !ok || e.ErrKind() != runtime.KindBudget {
		t.Fatalf("got %.80s, want a budget error", got.Inspect())
	}
	if used > 1<<20 {
		t.Errorf("a refused range allocated %d bytes", used)
	}
	used = heapDuring(func() { got = runCapsIn(t, 0, runtime.NewCapSet(), `range(1099511627776)`) })
	if e, ok := got.(*value.Error); !ok || e.ErrKind() != runtime.KindRuntime {
		t.Fatalf("with no limit: got %.80s, want the range cap's error", got.Inspect())
	}
	if used > 1<<20 {
		t.Errorf("a refused range allocated %d bytes", used)
	}
}

// Stability past Go's small-slice insertion sort (12 elements): 200
// strings of four values keep their order within each value.
func TestSortIsStableOnLongArrays(t *testing.T) {
	in := make([]value.Object, 200)
	for i := range in {
		in[i] = &value.String{Value: string(rune('d' - i*7%4))}
	}
	got := sortBuiltin(nil, func(int64) error { return nil }, &value.Array{Elements: in}).(*value.Array).Elements
	pos := map[value.Object]int{}
	for i, el := range in {
		pos[el] = i
	}
	for i := 1; i < len(got); i++ {
		a, b := got[i-1].(*value.String), got[i].(*value.String)
		if a.Value > b.Value || a.Value == b.Value && pos[a] > pos[b] {
			t.Fatalf("at %d: %q (was %d) before %q (was %d)", i, a.Value, pos[a], b.Value, pos[b])
		}
	}
}

// The cap is exact: maxRange integers are charged (and refused here by a
// 1-byte limit), one more is refused by the cap before any charge.
func TestRangeCapIsExact(t *testing.T) {
	for _, tc := range []struct{ src, kind string }{
		{`range(16777216)`, runtime.KindBudget},
		{`range(5, 16777221)`, runtime.KindBudget},
		{`range(16777217)`, runtime.KindRuntime},
		{`range(-1, 16777216)`, runtime.KindRuntime},
	} {
		got := runCapsIn(t, 1, runtime.NewCapSet(), tc.src)
		if e, ok := got.(*value.Error); !ok || e.ErrKind() != tc.kind {
			t.Errorf("%s: got %.80s, want a %s error", tc.src, got.Inspect(), tc.kind)
		}
	}
}
