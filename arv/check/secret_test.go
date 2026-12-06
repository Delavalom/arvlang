package check

import (
	"reflect"
	"testing"
)

// secret_env(name) needs env(name) under getenv's scope rule; secret(s)
// is pure. A secret in a request header changes nothing about its host.
func TestSecretEnvNeeds(t *testing.T) {
	for _, tt := range []struct {
		src          string
		needs, notes []string
	}{
		{`let t = secret_env("ARV_TOKEN");`, []string{"env=ARV_TOKEN"}, nil},
		{`let t = secret("x"); let u = secret; u("y");`, nil, nil},
		{`let n = "ARV_" + "TOKEN"; secret_env(n);`, []string{"env=ARV_TOKEN"}, nil},
		{`http({"url": "https://api.github.com/user", "headers": {"Authorization": "Bearer " + secret_env("GH_TOKEN")}});`,
			[]string{"net=api.github.com:443", "env=GH_TOKEN"}, nil},
		{`let f = fn(n) { secret_env(n) };`,
			nil, []string{"secret_env at 1:17: name not statically known"}},
		{`secret_env("");`,
			nil, []string{"secret_env at 1:1: never allowed: env: empty scope"}},
		{`secret_env();`,
			nil, []string{"secret_env at 1:1: never allowed: 0 arguments (it takes 1)"}},
		{`let f = secret_env;`,
			nil, []string{"secret_env at 1:9: used as a value: what it needs is not statically known"}},
	} {
		needs, notes := checked(t, tt.src)
		if !reflect.DeepEqual(needs, tt.needs) || !reflect.DeepEqual(notes, tt.notes) {
			t.Errorf("%s\nneeds = %q, want %q\nnotes = %q, want %q", tt.src, needs, tt.needs, notes, tt.notes)
		}
	}
}
