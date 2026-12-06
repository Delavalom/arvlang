# Embedding Arv in a Go host

The [README](../README.md) covers the language and the command line. This page is for a Go program that runs Arv and adds its own effects.

A Go program embeds Arv with `arv.Run(src, arv.Options{...})` and can add its own effects. Each one names the capability kind it needs and how a call's scope is found; the runtime checks the calling task's grants before it calls the host's function, and an effect without a kind can't be registered:

```go
arv.Run(src, arv.Options{
	Caps: []runtime.Capability{{Kind: "k8s", Scope: "staging"}},
	Effects: map[string]arv.Effect{
		"k8s_apply": {Kind: "k8s", Scope: namespaceArg, Fn: applyManifest},
	},
})
```

The script calls `k8s_apply("staging", manifest)` and hands the grant to a child with `spawn f() with [k8s("staging")]`. `Fn` gets the calling task (honour `t.Ctx`), returns Arv data or an error, and its errors become Arv errors of kind `effect`. `Options.Kinds` gives a kind its own coverage rule; the default is an exact match. `Scope`, `Fn` and `Covers` are called from many tasks at once and must be safe for concurrent use. `Fn` must not change its arguments (Arv values are immutable, and an integer from -128 to 1023 is one `*value.Integer` shared by every run in the process), and a value it returns belongs to the run: the host must never change it afterwards. `examples/host` is a runnable host with a fake cluster: `go run ./examples/host -allow staging`, and with `-record run.jsonl`, then `-replay run.jsonl` (the replay leaves the cluster empty). With `Options.Record`, each host call is logged as `host:<name>`; a replay (`Options.Replay`) binds the same `Effects` and `Kinds` but never calls `Fn`.

Two more hosts show this end to end: [`examples/codemode`](../examples/codemode) runs code a model wrote under a read-only grant, and [`examples/runbook`](../examples/runbook) adds `approve(role, summary)`, an approval that is logged like any effect and survives a restart.
