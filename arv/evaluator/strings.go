package evaluator

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

// stringHeaderSize is what a new String costs when it shares its bytes
// with a string that is already charged (trim, slice): its header.
const stringHeaderSize = 16

func init() {
	builtins["contains"] = &value.Builtin{Fn: stringTest("contains", strings.Contains)}
	builtins["starts_with"] = &value.Builtin{Fn: stringTest("starts_with", strings.HasPrefix)}
	builtins["ends_with"] = &value.Builtin{Fn: stringTest("ends_with", strings.HasSuffix)}
	builtins["replace"] = &value.Builtin{Charging: replace}
	builtins["trim"] = &value.Builtin{Charging: trim}
	builtins["upper"] = &value.Builtin{Charging: upper}
	builtins["lower"] = &value.Builtin{Charging: lower}
	builtins["join"] = &value.Builtin{Charging: join}
	builtins["slice"] = &value.Builtin{Charging: slice}
}

// stringArgs reads n STRING arguments for fn, or returns its error. Any other
// type is refused by type, a secret included.
func stringArgs(fn string, n int, args []value.Object) ([]string, *value.Error) {
	if len(args) != n {
		return nil, newError("%s: want %d arguments, got %d", fn, n, len(args))
	}
	out := make([]string, n)
	for i, a := range args {
		s, ok := a.(*value.String)
		if !ok {
			want, got := make([]string, n), make([]string, n)
			for j := range args {
				want[j], got[j] = value.STRING_VAL, string(args[j].Type())
			}
			return nil, newError("%s: want (%s), got (%s)", fn, strings.Join(want, ", "), strings.Join(got, ", "))
		}
		out[i] = s.Value
	}
	return out, nil
}

// stringTest is a builtin that asks test of two strings: contains(s,
// sub), starts_with(s, prefix), ends_with(s, suffix). Every string
// contains, starts and ends with "".
func stringTest(name string, test func(s, t string) bool) value.BuiltinFunction {
	return func(t *runtime.Task, args ...value.Object) value.Object {
		ss, e := stringArgs(name, 2, args)
		if e != nil {
			return e
		}
		return nativeBoolToBooleanObject(test(ss[0], ss[1]))
	}
}

// replace(s, old, new) is s with every non-overlapping old, left to right,
// replaced by new. An empty old is an error: Go would put new between
// every two characters, which no caller of replace means. s with no old
// in it comes back as itself, costing nothing; otherwise the result's
// exact length is charged before it is built.
func replace(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	ss, e := stringArgs("replace", 3, args)
	if e != nil {
		return e
	}
	s, old, repl := ss[0], ss[1], ss[2]
	if old == "" {
		return newError("replace: old is empty")
	}
	n := int64(strings.Count(s, old))
	if n == 0 {
		return args[0]
	}
	size, ok := addSize(int64(len(s))-n*int64(len(old)), n, int64(len(repl)))
	if !ok {
		return newError("replace: the result would be too long")
	}
	if err := charge(size); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	return &value.String{Value: strings.ReplaceAll(s, old, repl)}
}

// addSize is base + n*each, and false if that overflows an int64.
func addSize(base, n, each int64) (int64, bool) {
	if each != 0 && n > (math.MaxInt64-base)/each {
		return 0, false
	}
	return base + n*each, true
}

// trim(s) is s without leading and trailing white space (Unicode's, as
// Go's strings.TrimSpace). The result shares s's bytes.
func trim(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	s, e := oneString("trim", args)
	if e != nil {
		return e
	}
	r := strings.TrimSpace(s)
	if len(r) == len(s) {
		return args[0]
	}
	if err := charge(stringHeaderSize); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	return &value.String{Value: r}
}

// upper(s) and lower(s) map each character of s to its upper or lower
// case (Unicode's simple mapping, as Go's strings.ToUpper and ToLower).
// A byte that is not valid UTF-8 becomes U+FFFD, as Go writes it. The
// result can be longer than s (U+0250 is 2 bytes, its upper case 3), so
// its exact length is counted and charged before it is built.
func upper(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	return mapCase("upper", unicode.ToUpper, strings.ToUpper, charge, args)
}

func lower(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	return mapCase("lower", unicode.ToLower, strings.ToLower, charge, args)
}

func mapCase(fn string, rune1 func(rune) rune, all func(string) string, charge func(int64) error, args []value.Object) value.Object {
	s, e := oneString(fn, args)
	if e != nil {
		return e
	}
	var n int64
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		if r == utf8.RuneError && w == 1 {
			n += int64(utf8.RuneLen(utf8.RuneError))
			continue
		}
		n += int64(utf8.RuneLen(rune1(r)))
	}
	if err := charge(n); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	return &value.String{Value: all(s)}
}

// join(xs, sep) is the strings of xs with sep between each two. An
// element that is not a STRING is an error that names its index. The
// result's length is charged before it is built.
func join(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	if len(args) != 2 {
		return newError("join: want 2 arguments, got %d", len(args))
	}
	arr, ok1 := args[0].(*value.Array)
	sep, ok2 := args[1].(*value.String)
	if !ok1 || !ok2 {
		return newError("join: want (ARRAY, STRING), got (%s, %s)", args[0].Type(), args[1].Type())
	}
	var size int64
	for i, el := range arr.Elements {
		s, ok := el.(*value.String)
		if !ok {
			return newError("join: element %d is %s, want STRING", i, el.Type())
		}
		size += int64(len(s.Value)) // each is already held, so no sum of them overflows
	}
	if n := int64(len(arr.Elements)); n > 1 {
		var ok bool
		if size, ok = addSize(size, n-1, int64(len(sep.Value))); !ok {
			return newError("join: the result would be too long")
		}
	}
	if err := charge(size); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	var b strings.Builder
	b.Grow(int(size))
	for i, el := range arr.Elements {
		if i > 0 {
			b.WriteString(sep.Value)
		}
		b.WriteString(el.(*value.String).Value)
	}
	return &value.String{Value: b.String()}
}

// slice(x, start, end) is the part of x from index start up to, not
// including, end: bytes of a string (as len counts them) or elements of
// an array. 0 <= start <= end <= len(x) must hold; anything else is an
// error, as an index out of bounds is. A string may not be cut inside
// the UTF-8 encoding of a character. A string's slice shares its bytes;
// an array's is a new array, charged before it is built.
func slice(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	if len(args) != 3 {
		return newError("slice: want 3 arguments, got %d", len(args))
	}
	i, ok1 := args[1].(*value.Integer)
	j, ok2 := args[2].(*value.Integer)
	switch args[0].(type) {
	case *value.String, *value.Array:
		if ok1 && ok2 {
			return sliceOf(args[0], i.Value, j.Value, charge)
		}
	}
	return newError("slice: want (STRING or ARRAY, INTEGER, INTEGER), got (%s, %s, %s)",
		args[0].Type(), args[1].Type(), args[2].Type())
}

func sliceOf(x value.Object, i, j int64, charge func(int64) error) value.Object {
	var n int64
	s, isStr := x.(*value.String)
	if isStr {
		n = int64(len(s.Value))
	} else {
		n = int64(len(x.(*value.Array).Elements))
	}
	if i < 0 || i > j || j > n {
		return newError("slice: 0 <= start <= end <= %d does not hold for start %d, end %d", n, i, j)
	}
	if !isStr {
		if err := charge(arrayElemSize * (j - i)); err != nil {
			return errorOf(err, runtime.KindBudget)
		}
		return &value.Array{Elements: append([]value.Object(nil), x.(*value.Array).Elements[i:j]...)}
	}
	for _, k := range []int64{i, j} {
		if insideRune(s.Value, int(k)) {
			return newError("slice: index %d is inside the UTF-8 encoding of a character", k)
		}
	}
	if j-i == n {
		return x
	}
	if err := charge(stringHeaderSize); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	return &value.String{Value: s.Value[i:j]}
}

// insideRune reports whether a cut of s at byte k splits the encoding of
// a valid multi-byte character. A byte that is not valid UTF-8 is a
// character of its own, as len counts it, so text that is not UTF-8 can be
// cut at any of its bytes. The lead byte of an encoding that spans k is
// the nearest byte before k that is not a continuation byte.
func insideRune(s string, k int) bool {
	for j := k - 1; j >= 0 && j >= k-(utf8.UTFMax-1); j-- {
		if utf8.RuneStart(s[j]) {
			_, w := utf8.DecodeRuneInString(s[j:])
			return w > 1 && j+w > k
		}
	}
	return false
}
