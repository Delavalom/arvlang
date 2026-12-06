package evaluator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/delavalom/arvlang/arv/llm"
	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

// A prompt, goal or description holding a secret is refused before any
// model call: the provider never sees a request.
func TestSecretNeverReachesAModel(t *testing.T) {
	t.Setenv(tokenVar, canaryToken)
	for _, src := range []string{
		`ask("` + sonnet + `", "q" + s)`,
		`agent("` + sonnet + `", s, {"t": fn() { "x" }})`,
		`agent("` + sonnet + `", "g", {"t": fn() { "x" }}, {"t": "d" + s})`,
	} {
		f := llm.NewFake(llm.TextReply("hi", 5, 5))
		got, _ := runLLM(t, secretPrelude+src, fakeHost(f, nil), runtime.Limits{},
			envGrant(t), grant(t, runtime.LLM, sonnet), grant(t, runtime.Tool, "t"))
		wantKindHas(t, got, runtime.KindRuntime, "a secret is never sent to a model")
		if n := len(f.Calls()); n != 0 {
			t.Fatalf("%s: %d model calls", src, n)
		}
	}
}

// A tool whose result holds a secret: the model gets an error result that
// names no value, in the style of a redacted denial, and the agent goes
// on. No request to the model holds the text.
func TestSecretToolResultIsRefused(t *testing.T) {
	t.Setenv(tokenVar, canaryToken)
	for _, tool := range []string{`fn() { s }`, `fn() { {"token": [s]} }`, `fn() { "Bearer " + s }`} {
		f := llm.NewFake(
			llm.ToolUseReply(20, 10, llm.ToolUse("t1", "leak", `{}`)),
			llm.TextReply("done", 40, 5),
		)
		src := secretPrelude + `agent("` + sonnet + `", "go", {"leak": ` + tool + `})`
		got, out := runLLM(t, src, fakeHost(f, nil), runtime.Limits{},
			envGrant(t), grant(t, runtime.LLM, sonnet), grant(t, runtime.Tool, "leak"))
		if got.Inspect() != "done" || out != "" {
			t.Fatalf("%s: got %s", tool, got.Inspect())
		}
		calls := f.Calls()
		res := toolResults(t, calls[1])
		if len(res) != 1 || !res[0].IsError || res[0].Text != secretToolResult {
			t.Fatalf("%s: tool results = %+v", tool, res)
		}
		for _, c := range calls {
			b, _ := json.Marshal(c)
			noCanary(t, "a model request", string(b))
		}
	}
}

// Both engines agree on secrets: values, errors, positions, steps and
// bytes (JoinSecretCost is charged before the join, as a concatenation).
func TestSecretEnginesAgree(t *testing.T) {
	for _, src := range []string{
		`let a = secret("abc"); [a, "Bearer " + a, a + a + "x" + "y"]`,
		`let a = secret("abc"); let b = "p" + a; b + b + b + b`,
		`let a = secret("abc"); a == a`,
		`let a = secret("abc"); puts("x", a)`,
		`let a = secret("abc"); "v=${a}"`,
		`let a = secret("abc"); json([a])`,
		`let a = secret("abc"); a + 1`,
		`match secret("x") + [1] { ok(v) => v, err(e) => e["message"] }`,
		`let a = secret("abc"); match a < a { ok(v) => v, err(e) => e["message"] }`,
	} {
		sameOnBothEngines(t, src)
	}
}

// What a secret costs, beyond the program's code: one part for secret(s),
// whose bytes are the string's; a join charges value.JoinSecretCost
// before it builds (I6).
func TestSecretCharges(t *testing.T) {
	cost := func(src string) int64 {
		return fitBelow(t, false, src, func(n int64) runtime.Limits { return runtime.Limits{AllocBytes: n} }, 1<<20)
	}
	const pre = `let a = "abcdefgh"; let b = "Bearer "; `
	plain := cost(pre + `len(a)`) // the same nodes, an INTEGER result
	one := cost(pre + `secret(a)`)
	if one-plain != value.SecretPartSize {
		t.Fatalf("secret(s) costs %d, want %d", one-plain, value.SecretPartSize)
	}
	joined := cost(pre + `b + secret(a)`)
	if want := int64(len("Bearer ")) + 2*value.SecretPartSize; joined-one != want {
		t.Fatalf("the join costs %d, want %d", joined-one, want)
	}
}

// A host effect never gets a secret, in any argument, not even to compute
// its scope: the call is refused before Scope or Fn runs.
func TestSecretNeverReachesAHostEffect(t *testing.T) {
	k := k8sKinds(t)
	staging := runtime.Capability{Kind: "k8s", Scope: "staging"}
	for _, src := range []string{`apply("staging", secret("m"))`, `apply(secret("staging"), "m")`, `apply("staging", ["m", {"k": secret("m")}])`} {
		f := &fakeK8s{}
		got := runHost(t, k, map[string]Effect{"apply": f.effect()}, src, staging)
		wantKindHas(t, got, runtime.KindRuntime, "apply: a secret cannot be shown")
		if f.count() != 0 {
			t.Fatalf("%s: the host ran %d times", src, f.count())
		}
	}
}

// puts's plain Fn, which no program reaches (applyFunction runs
// Interpreter.puts instead), refuses a secret too.
func TestSecretPlainPutsRefuses(t *testing.T) {
	var out strings.Builder
	root := runtime.NewRoot(context.Background(), runtime.NewCapSet(), &out)
	got := putsBuiltin.Fn(root, &value.String{Value: "a"}, &value.Array{Elements: []value.Object{value.NewSecret(canaryToken)}})
	if !isError(got) || strings.Contains(out.String(), canaryToken) {
		t.Fatalf("got %s, printed %q", got.Inspect(), out.String())
	}
}
