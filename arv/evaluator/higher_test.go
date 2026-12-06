package evaluator

import (
	"bytes"
	"context"
	"testing"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

func TestMapFilterReduce(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`map([1, 2, 3], fn(x) { x * 2 })`, `[2, 4, 6]`},
		{`map([], fn(x) { x })`, `[]`},
		{`map(["a", "b"], upper)`, `[A, B]`}, // a builtin is a function too
		{`map([[1], [1, 2]], len)`, `[1, 2]`},
		{`let k = 10; map(range(3), fn(i) { i + k })`, `[10, 11, 12]`},
		{`filter([1, 2, 3, 4], fn(x) { x > 2 })`, `[3, 4]`},
		{`filter(["a", "bb"], fn(s) { len(s) == 1 })`, `[a]`},
		{`filter([], fn(x) { true })`, `[]`},
		{`reduce([1, 2, 3], 0, fn(acc, x) { acc + x })`, `6`},
		{`reduce([], "init", fn(acc, x) { acc + x })`, `init`},
		{`reduce(["a", "b"], "", fn(acc, x) { acc + x + "," })`, `a,b,`},
		// return leaves the callback, not the caller.
		{`let f = fn() { let r = map([1, 2], fn(x) { return x + 1; 0 }); [r, "after"] }; f()`, `[[2, 3], after]`},
		// The callback's output comes in element order.
		{`map([1, 2], fn(x) { puts(x); x })`, `[1, 2]`},
	} {
		if _, got := runOut(t, tc.in); got.Inspect() != tc.want {
			t.Errorf("%s = %s, want %s", tc.in, got.Inspect(), tc.want)
		}
	}
}

func TestMapFilterReduceErrors(t *testing.T) {
	for _, tc := range []struct{ in, want, pos string }{
		{`map([1])`, `map: want 2 arguments, got 1`, "1:1"},
		{`map(1, fn(x) { x })`, `map: want (ARRAY, FUNCTION), got (INTEGER, FUNCTION)`, "1:1"},
		{`map([1], 1)`, `map: want (ARRAY, FUNCTION), got (ARRAY, INTEGER)`, "1:1"},
		{`filter([1], fn(x) { x })`, `filter: the function returned INTEGER for element 0, want BOOLEAN`, "1:1"},
		{`filter("ab", fn(x) { true })`, `filter: want (ARRAY, FUNCTION), got (STRING, FUNCTION)`, "1:1"},
		{`reduce([1], fn(a, x) { a })`, `reduce: want 3 arguments, got 2`, "1:1"},
		{`reduce([1], 0, "f")`, `reduce: want (ARRAY, any, FUNCTION), got (ARRAY, INTEGER, STRING)`, "1:1"},
		// A callback's own error keeps its position, inside the callback.
		{`map([1, 0], fn(x) {
  10 / x })`, `division by zero`, "2:3"},
		{`map([1], fn(a, b) { a })`, `wrong number of arguments: want=2, got=1`, "1:1"},
		{`reduce([1], 0, fn(x) { x })`, `wrong number of arguments: want=1, got=2`, "1:1"},
	} {
		_, got := runOut(t, tc.in)
		if e, ok := got.(*value.Error); !ok || e.Message != tc.want || e.Pos != tc.pos {
			t.Errorf("%s = %s at %v, want %q at %s", tc.in, got.Inspect(), got.(*value.Error).Pos, tc.want, tc.pos)
		}
	}
}

// The first failing element stops the walk: no later element runs.
func TestMapStopsAtTheFirstError(t *testing.T) {
	out, got := runOut(t, `map([1, 2, 3], fn(x) { puts(x); if (x == 2) { error("stop") } else { x } })`)
	if e, ok := got.(*value.Error); !ok || e.Message != "stop" || out != "1\n2\n" {
		t.Fatalf("got %s, printed %q", got.Inspect(), out)
	}
}

// I6: each element ticks steps, even with a callback that is a builtin and
// evaluates no node, so a steps limit bounds a walk over a long array.
func TestHigherOrderBuiltinsTickSteps(t *testing.T) {
	for _, src := range []string{
		`map(range(100000), str)`,
		`filter(range(100000), fn(x) { true })`,
		`reduce(range(100000), 0, fn(a, x) { a })`,
	} {
		got := runEngine(t, false, src, runtime.Limits{Steps: 5000})
		if got.kind != runtime.KindBudget {
			t.Errorf("%s under 5000 steps: %+v, want a steps budget error", src, got)
		}
	}
}

// map and filter charge their result before they walk: a limit too small
// for the result refuses the call before the callback runs.
func TestMapFilterCharge(t *testing.T) {
	checkCosts(t, []costCase{
		{`let xs = ["a", "b", "c"]; `, `map(xs, len)`, 3 * arrayElemSize},
		// filter charges the most it can keep; each call charges its
		// environment and binding, as any call does.
		{`let xs = ["a", "b", "c"]; let f = fn(x) { x == "b" }; `, `filter(xs, f)`, 3*arrayElemSize + 3*(envSize+bindingSize)},
		{`let xs = [1, 2]; let f = fn(a, x) { a + x }; `, `reduce(xs, 0, f)`, 2 * (envSize + 2*bindingSize)},
	})
	var out bytes.Buffer
	root := runtime.NewRoot(context.Background(), runtime.NewCapSet(), &out)
	in := New(root)
	b := runtime.Root(runtime.Limits{AllocBytes: functionSize + 4*arrayElemSize - 1})
	got := in.withScope(frame{runtime.NewScope(root.Ctx), b}, func() value.Object {
		return in.Eval(parse(t, `map([1, 2], fn(x) { puts(x); x })`), value.NewEnvironment())
	})
	if e, ok := got.(*value.Error); !ok || e.ErrKind() != runtime.KindBudget || out.Len() != 0 {
		t.Fatalf("got %s, printed %q: the callback ran before the charge", got.Inspect(), out.String())
	}
}

// I7: a callback's effects go through the gate as any other call's do:
// map holds no grant of its own, so a callback cannot reach further than
// the task.
func TestMapCallbackEffectsNeedGrants(t *testing.T) {
	_, got := runOut(t, `map(["/etc/hosts"], read_file)`)
	if e, ok := got.(*value.Error); !ok || e.ErrKind() != runtime.KindCapability {
		t.Fatalf("got %s, want a capability error", got.Inspect())
	}
}
