package arv

import (
	"bytes"
	"errors"
	"strings"

	"github.com/delavalom/arvlang/arv/runtime"
)

// A random expression in the Phase 5E syntax, written twice: as the
// ergonomic form and as the hand-written code it means (pE-plan-1.md):
//
//	h.k          h["k"]
//	a && b       if (a) { b } else { false }
//	a || b       if (a) { true } else { b }
//	"t${e}u"     "t" + str(e) + "u"   (empty pieces left out)
//	if (c) { x } else if (d) { y } else { z }
//	             if (c) { x } else { if (d) { y } else { z } }
//
// Every other node is written the same way in both. The two programs must
// give the same value or error, print the same output, and be charged the
// same steps and bytes (ergo_prop_test.go).

// egen reads choices from bytes; once they run out every choice is 0, so
// any input gives a finite expression.
type egen struct {
	b     []byte
	i     int
	nodes int
}

func (g *egen) next() int {
	if g.i >= len(g.b) {
		return 0
	}
	g.i++
	return int(g.b[g.i-1])
}

type enode struct {
	kind  string // atom, field, and, or, bin, if, elif, not, neg, tick, spawn, ret, brk, cont, while, interp
	text  string // atom: its source; field: the key; bin: the operator
	kids  []*enode
	texts []string // interp: len(kids)+1 text pieces
}

// The atoms hold no ${, so any of them can sit inside ${...}; since Phase
// 10 that includes string literals, with braces, a // and an escaped \${
// in them. (1 / 0) fails; h.missing is nil.
var eAtoms = []string{"0", "1", "7", "a", "b", "s", "xs", "true", "false", "(1 / 0)", "tick(a)",
	`"q"`, `"}"`, `"{ //"`, `"\${a}"`, `", "`}

var eFields = []string{"up", "n", "name", "missing", "in", "sub"}

var eBinops = []string{"==", "!=", "<", ">", "<=", ">=", "+", "-", "*"}

// Text pieces of an interpolated string. None ends in a backslash or a
// lone $, so no piece can join the next ${ into something else; \${ is the
// escape, written the same in both forms.
var eTexts = []string{"", "", "a", " ", "x-y", `\${n}`, "{", "}", "$a", `\a`, "\n"}

const eMaxNodes = 40

// gen builds an expression; inStr is true inside ${...}, where an
// interpolated string (it needs quotes) cannot appear.
func (g *egen) gen(depth int, inStr bool) *enode {
	g.nodes++
	c := g.next()
	if depth == 0 || g.nodes > eMaxNodes || c%3 == 0 {
		if c&32 != 0 {
			return g.field()
		}
		return &enode{kind: "atom", text: eAtoms[g.next()%len(eAtoms)]}
	}
	switch k := (c / 3) % 9; {
	case k <= 1:
		return &enode{kind: "and", kids: []*enode{g.gen(depth-1, inStr), g.gen(depth-1, inStr)}}
	case k <= 3:
		return &enode{kind: "or", kids: []*enode{g.gen(depth-1, inStr), g.gen(depth-1, inStr)}}
	case k == 4:
		op := eBinops[g.next()%len(eBinops)]
		return &enode{kind: "bin", text: op, kids: []*enode{g.gen(depth-1, inStr), g.gen(depth-1, inStr)}}
	case k == 5 && c&64 != 0: // else if: two conditions, three values
		n := &enode{kind: "elif"}
		for i := 0; i < 5; i++ {
			n.kids = append(n.kids, g.gen(depth-1, inStr))
		}
		return n
	case k == 5:
		return &enode{kind: "if", kids: []*enode{g.gen(depth-1, inStr), g.gen(depth-1, inStr), g.gen(depth-1, inStr)}}
	case k == 6:
		kinds := []string{"not", "neg", "tick", "spawn", "ret", "brk", "cont", "while"}
		n := &enode{kind: kinds[g.next()%len(kinds)], kids: []*enode{g.gen(depth-1, inStr)}}
		if n.kind != "not" && n.kind != "neg" && n.kind != "tick" && n.kind != "spawn" {
			// ret, brk, cont, while: the condition, then a value
			n.kids = append(n.kids, g.gen(depth-1, inStr))
		}
		return n
	case inStr:
		return g.field()
	default:
		n := &enode{kind: "interp", texts: []string{eTexts[g.next()%len(eTexts)]}}
		for parts := 1 + g.next()%3; parts > 0; parts-- {
			n.kids = append(n.kids, g.gen(depth-1, true))
			n.texts = append(n.texts, eTexts[g.next()%len(eTexts)])
		}
		return n
	}
}

func (g *egen) field() *enode {
	n := &enode{kind: "field", text: eFields[g.next()%len(eFields)]}
	if n.text == "sub" && g.next()%2 == 0 {
		return &enode{kind: "field", text: "k", kids: []*enode{n}}
	}
	return n
}

// write renders n; ergonomic picks the form.
func (n *enode) write(ergonomic bool) string {
	k := func(i int) string { return n.kids[i].write(ergonomic) }
	switch n.kind {
	case "atom":
		return n.text
	case "field":
		base := "h"
		if len(n.kids) > 0 {
			base = k(0)
		}
		if ergonomic {
			return base + "." + n.text
		}
		return base + `["` + n.text + `"]`
	case "and":
		if ergonomic {
			return "(" + k(0) + " && " + k(1) + ")"
		}
		return "(if (" + k(0) + ") { " + k(1) + " } else { false })"
	case "or":
		if ergonomic {
			return "(" + k(0) + " || " + k(1) + ")"
		}
		return "(if (" + k(0) + ") { true } else { " + k(1) + " })"
	case "bin":
		return "(" + k(0) + " " + n.text + " " + k(1) + ")"
	case "if":
		return "(if (" + k(0) + ") { " + k(1) + " } else { " + k(2) + " })"
	case "elif":
		if ergonomic {
			return "(if (" + k(0) + ") { " + k(1) + " } else if (" + k(2) + ") { " + k(3) + " } else { " + k(4) + " })"
		}
		return "(if (" + k(0) + ") { " + k(1) + " } else { if (" + k(2) + ") { " + k(3) + " } else { " + k(4) + " } })"
	case "brk": // Phase 10: break in a for, from a nested if
		return "(for i in [1, 2, 3] { if (i == 2) { if (" + k(0) + ") { break } }; [i, " + k(1) + "] })"
	case "cont": // continue in a for, from a value position
		return "(for i in [1, 2, 3] { [i, if (" + k(0) + ") { continue } else { " + k(1) + " }] })"
	case "while": // a while with continue and break, in its own function
		return "fn() { let w = 0; while (w < 3) { let w = w + 1; if (w == 1) { continue }; if (" + k(0) + ") { break }; tick(" + k(1) + ") }; w }()"
	case "not":
		return "(!" + k(0) + ")"
	case "neg":
		return "(-" + k(0) + ")"
	case "tick":
		return "tick(" + k(0) + ")"
	case "spawn":
		return "(await spawn tick(" + k(0) + "))"
	case "ret":
		// A return in a value position (roadmap A1): it leaves the
		// enclosing function, or ends the program at top level.
		return "(if (" + k(0) + ") { return " + k(1) + " } else { 0 })"
	}
	// interp
	var b strings.Builder
	if ergonomic {
		b.WriteByte('"')
		for i, kid := range n.kids {
			b.WriteString(n.texts[i] + "${" + kid.write(true) + "}")
		}
		b.WriteString(n.texts[len(n.kids)] + `"`)
		return b.String()
	}
	var parts []string
	for i, kid := range n.kids {
		if n.texts[i] != "" {
			parts = append(parts, `"`+n.texts[i]+`"`)
		}
		parts = append(parts, "str("+kid.write(false)+")")
	}
	if last := n.texts[len(n.kids)]; last != "" {
		parts = append(parts, `"`+last+`"`)
	}
	return "(" + strings.Join(parts, " + ") + ")"
}

// ePrelude binds the atoms. h's pairs are printed one at a time only (sub
// has one pair), so output never depends on map order.
const ePrelude = `let a = 5; let b = true; let s = "str"; let xs = [1, "q", [true]];` + "\n" +
	`let h = {"up": true, "n": 3, "name": "bob", "in": -2, "sub": {"k": 1}};` + "\n" +
	"let tick = fn(v) { puts(v); v };\n"

// eProgram is the whole program for one form.
func eProgram(n *enode, ergonomic bool) string {
	return ePrelude + "let r = " + n.write(ergonomic) + ";\nputs(r)"
}

// eOutcome is what one run gave, positions aside (the two sources differ).
type eOutcome struct {
	value, err, kind, out string
}

func eRun(src string, l runtime.Limits) eOutcome {
	var out bytes.Buffer
	v, err := Run(src, Options{Out: &out, Limits: l})
	o := eOutcome{out: out.String()}
	var ae *Error
	switch {
	case errors.As(err, &ae):
		o.err, o.kind = ae.Msg, ae.Kind
	case err != nil:
		o.err = "go: " + err.Error()
	default:
		o.value = v.Inspect()
	}
	return o
}

// eFit is the smallest limit, made by limit, under which src stops with
// no budget error: the exact steps or bytes src is charged (the root
// charges its last partial chunk when it closes).
func eFit(src string, limit func(int64) runtime.Limits) (int64, bool) {
	lo, hi := int64(1), int64(1<<24)
	if eRun(src, limit(hi)).kind == runtime.KindBudget {
		return 0, false
	}
	for lo < hi {
		mid := (lo + hi) / 2
		if eRun(src, limit(mid)).kind == runtime.KindBudget {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo, true
}

func eSteps(n int64) runtime.Limits { return runtime.Limits{Steps: n} }
func eBytes(n int64) runtime.Limits { return runtime.Limits{AllocBytes: n} }
