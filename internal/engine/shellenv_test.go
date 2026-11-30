package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// last returns the value of the last pair of env that sets name, and whether
// there is one.
func last(env []string, name string) (value string, found bool) {
	for _, pair := range env {
		if v, ok := strings.CutPrefix(pair, name+"="); ok {
			value, found = v, true
		}
	}
	return value, found
}

func TestShellEnvLevel(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	for _, c := range []struct{ inherited, want string }{
		{"", "1"},
		{"0", "1"},
		{"5", "6"},
		{" 7 ", "8"},
		{"+7", "8"},
		{"010", "11"},
		{"abc", "1"},
		{"7a", "1"},
		{"-4", "0"},
		{"998", "999"},
		{"999", "1"},
		{"99999999999999999999", "1"},
	} {
		got, _ := last(shellEnv([]string{"SHLVL=" + c.inherited}), "SHLVL")
		if got != c.want {
			t.Errorf("SHLVL %q: got %q, want %q", c.inherited, got, c.want)
		}
	}
	if got, _ := last(shellEnv(nil), "SHLVL"); got != "1" {
		t.Errorf("no SHLVL: got %q, want \"1\"", got)
	}
}

func TestShellEnvDirectories(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	physical, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(physical, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(physical)

	for _, c := range []struct{ name, inherited, want string }{
		{"none", "", physical},
		{"link", link, link},
		{"another directory", "/", physical},
		{"relative", ".", physical},
	} {
		t.Setenv("PWD", c.inherited)
		got, _ := last(shellEnv(os.Environ()), "PWD")
		if got != c.want {
			t.Errorf("PWD %s: got %q, want %q", c.name, got, c.want)
		}
	}

	for _, c := range []struct {
		old  string
		kept bool
	}{
		{link, true},
		{".", true},
		{"", false},
		{physical + "/missing", false},
	} {
		if _, found := last(shellEnv([]string{"OLDPWD=" + c.old}), "OLDPWD"); found != c.kept {
			t.Errorf("OLDPWD %q: kept %t, want %t", c.old, found, c.kept)
		}
	}
}

func TestShellEnvKeepsTheRest(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	environ := []string{"A.B=1", "_=/usr/bin/gubia", "EMPTY=", "__=2"}
	given := slices.Clone(environ)
	env := shellEnv(environ)
	if !slices.Equal(environ, given) {
		t.Errorf("the argument changed: %q", environ)
	}
	if _, found := last(env, "_"); found {
		t.Errorf("`_` is still there: %q", env)
	}
	for _, name := range []string{"A.B", "EMPTY", "__"} {
		if _, found := last(env, name); !found {
			t.Errorf("%s is gone: %q", name, env)
		}
	}
}
