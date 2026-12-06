package evaluator

import (
	"os"

	"github.com/delavalom/arvlang/arv/runtime"
	"github.com/delavalom/arvlang/arv/value"
)

func init() {
	builtins["secret"] = &value.Builtin{Charging: secretOf}
	builtins["secret_env"] = &value.Builtin{Charging: secretEnv, Effect: "secret_env"}
}

// secretRefused is the message for a secret where its text would be shown,
// compared, measured or sent anywhere but a request header. It never holds
// the text: it names the place, not the value.
func secretRefused(where string) *value.Error {
	return newError("%s: a secret cannot be shown, compared or turned into text", where)
}

// secret(s) is the string s as a secret (value.Secret). It is pure and
// shares s's bytes, so it costs one part. A secret is itself. If s came
// from an effect (getenv, read_file, http), the log already holds its text:
// secret_env is the way to read one that is never logged.
func secretOf(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	if len(args) != 1 {
		return newError("secret: want 1 argument, got %d", len(args))
	}
	switch a := args[0].(type) {
	case *value.Secret:
		return a
	case *value.String:
		if err := charge(value.SecretPartSize); err != nil {
			return errorOf(err, runtime.KindBudget)
		}
		return value.NewSecret(a.Value)
	}
	return newError("secret: argument must be STRING, got %s", args[0].Type())
}

// secret_env(name) is the environment variable name as a secret. It needs
// env(name), as getenv does. It is an effect, so the log records it, but
// as its SHA-256 alone (value.Encode): a replay gets a secret whose text it
// does not know, which is enough, since every request it reaches is
// replayed too and compared by digest. It charges the text and one part.
func secretEnv(t *runtime.Task, charge func(int64) error, args ...value.Object) value.Object {
	name, errObj := oneString("secret_env", args)
	if errObj != nil {
		return errObj
	}
	want, err := runtime.New(runtime.Env, name)
	if err != nil {
		return newError("secret_env: %s", err)
	}
	if err := t.Require(want); err != nil {
		return errorOf(err, runtime.KindCapability)
	}
	text := os.Getenv(name)
	if err := charge(int64(len(text)) + value.SecretPartSize); err != nil {
		return errorOf(err, runtime.KindBudget)
	}
	return value.NewSecret(text)
}

// relearn is a replayed secret_env's result in a resumed run: the variable
// read again, if it still has the text the log has the hash of. The run
// goes live after its records are used, and a live request needs the
// text. It needs the grant the recording had (the resume checks they
// match). If the variable is unset, changed or not granted, the secret
// stays one whose text is unknown, and a live request that sends it fails
// (unknownSecret).
func relearn(t *runtime.Task, args []value.Object, s *value.Secret) *value.Secret {
	if t.Log() == nil || t.Log().Mode() != runtime.Resume || len(args) != 1 {
		return s
	}
	name, ok := args[0].(*value.String)
	if !ok {
		return s
	}
	want, err := runtime.New(runtime.Env, name.Value)
	if err != nil || t.Require(want) != nil {
		return s
	}
	if again := value.NewSecret(os.Getenv(name.Value)); again.Digest() == s.Digest() {
		return again
	}
	return s
}

// unknownSecret is the error for a live request whose header holds a
// secret this run knows only the hash of: replayed from the log in a
// resumed run, its variable since unset or changed.
func unknownSecret(header string) *value.Error {
	return newErrorKind(runtime.KindReplay, "http: header %s holds a secret this run knows only the hash of: "+
		"secret_env was replayed from the log, and the variable no longer has the recorded value", quoteClipped(header))
}

// noSecretToModel refuses a call to ask or agent that has a secret in any
// argument (model, prompt or goal, tools, descriptions), before anything is
// checked or sent: a model never sees a secret.
func noSecretToModel(fn string, args []value.Object) *value.Error {
	for _, a := range args {
		if value.HoldsSecret(a) {
			return newError("%s: a secret is never sent to a model", fn)
		}
	}
	return nil
}

// secretToolResult is what a model gets instead of a tool's result that
// holds a secret: an error result naming no value, as a denial does
// (runtime.DeniedError.Redacted).
const secretToolResult = "secret refused: a tool result cannot hold a secret"
