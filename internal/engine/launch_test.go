package engine

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"gubia/internal/catalog"
	"gubia/internal/testenv"
)

const (
	promptBytes = "the prompt\nwith no final newline"
	staleBytes  = "left by an earlier launch, longer than what the agent writes\n"
)

// fixture is the isolated setup of one launch: the recording fake CLI under the
// name `agent` on the PATH, and the files of an iteration.
type fixture struct {
	bin, record string
	launch      Launch
}

// newFixture also gives the engine what the agent must not get from it: bytes on
// its stdin, another locale and a laxer umask.
func newFixture(t *testing.T) fixture {
	t.Helper()
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())

	scratch := t.TempDir()
	bin := filepath.Join(scratch, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	recorder, err := filepath.Abs("../../tests/fixtures/recording-cli.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(recorder, filepath.Join(bin, "agent")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	records := filepath.Join(scratch, "records")
	t.Setenv("FAKE_CLI_RECORD_DIR", records)
	t.Setenv("FAKE_CLI_EXIT_CODE", "0")
	t.Setenv("FAKE_CLI_STDOUT", "agent stdout")
	t.Setenv("FAKE_CLI_STDERR", "agent stderr")
	t.Setenv("LC_ALL", "C.UTF-8")
	t.Setenv("INHERITED_ONLY", "from the engine")
	t.Setenv("OVERRIDDEN", "from the engine")
	// What a shell rewrites before it runs a command.
	t.Setenv("SHLVL", "4")
	t.Setenv("PWD", "/")
	t.Setenv("OLDPWD", filepath.Join(scratch, "missing"))
	t.Setenv("_", "/usr/bin/gubia")

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write.WriteString("engine stdin"); err != nil {
		t.Fatal(err)
	}
	write.Close()
	stdin := os.Stdin
	os.Stdin = read

	umask := syscall.Umask(0o022)
	t.Cleanup(func() {
		syscall.Umask(umask)
		os.Stdin = stdin
		read.Close()
	})

	f := fixture{
		bin:    bin,
		record: filepath.Join(records, "1"),
		launch: Launch{
			Invocation: catalog.Invocation{
				Argv:   []string{"agent"},
				Prompt: "stdin",
				Output: "stdout",
			},
			PromptPath: filepath.Join(scratch, "1.prompt"),
			StdoutPath: filepath.Join(scratch, "1.out"),
			StderrPath: filepath.Join(scratch, "1.err"),

			ConsolePath: filepath.Join(scratch, "1.console"),
		},
	}
	writeFile(t, f.launch.PromptPath, promptBytes)
	return f
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// nulList splits the NUL-terminated entries of a record file.
func nulList(t *testing.T, path string) []string {
	t.Helper()
	content := readFile(t, path)
	if content == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(content, "\x00"), "\x00")
}

// environment maps each name of pairs to its value; the last pair wins.
func environment(pairs []string) map[string]string {
	env := map[string]string{}
	for _, pair := range pairs {
		name, value, _ := strings.Cut(pair, "=")
		env[name] = value
	}
	return env
}

// Every `@test` case of tests/invoke_agent_launch.bats, deleted with the bash
// engine:
//   - "invoke_agent launches with setsid (new group), stdin /dev/null and separate logs"
//     is TestLaunch "prompt in a file leaves stdin empty".
//   - "invoke_agent with stdin prompt: the agent's fd 0 receives the prompt, not the engine's stdin"
//     is TestLaunch "prompt on stdin" and TestIterationAgentFiles "prompt on
//     stdin".
func TestLaunch(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, f *fixture)
		// wantEnv holds what the agent gets besides the inherited environment
		// and what a shell rewrites of it.
		wantEnv   map[string]string
		wantStdin string
	}{
		{
			name:      "prompt on stdin",
			change:    func(*testing.T, *fixture) {},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: promptBytes,
		},
		{
			name: "prompt in a file leaves stdin empty",
			change: func(_ *testing.T, f *fixture) {
				f.launch.Invocation.Prompt = "file"
				f.launch.Invocation.Argv = []string{"agent", "--prompt", f.launch.PromptPath}
			},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: "",
		},
		{
			name: "arguments reach the agent without a shell",
			change: func(_ *testing.T, f *fixture) {
				f.launch.Invocation.Argv = []string{"agent", "", "two words", "$HOME", "*", "--", "a\nb"}
			},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: promptBytes,
		},
		{
			name: "catalog env is added and wins over the inherited one",
			change: func(_ *testing.T, f *fixture) {
				f.launch.Invocation.Env = []string{"ADDED=a=b c", "EMPTY=", "OVERRIDDEN=from the catalog", "SHLVL=catalog"}
			},
			wantEnv: map[string]string{
				"LC_ALL": "C", "ADDED": "a=b c", "EMPTY": "", "OVERRIDDEN": "from the catalog",
				"SHLVL": "catalog",
			},
			wantStdin: promptBytes,
		},
		{
			name: "catalog env wins over LC_ALL",
			change: func(_ *testing.T, f *fixture) {
				f.launch.Invocation.Env = []string{"LC_ALL=POSIX"}
			},
			wantEnv:   map[string]string{"LC_ALL": "POSIX"},
			wantStdin: promptBytes,
		},
		{
			name: "command searched in the PATH of the catalog",
			change: func(t *testing.T, f *fixture) {
				// Only the PATH that the catalog sets holds the command.
				if err := os.Rename(filepath.Join(f.bin, "agent"), filepath.Join(f.bin, "catalog-only")); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", "/usr/bin:/bin")
				f.launch.Invocation.Argv = []string{"catalog-only"}
				f.launch.Invocation.Env = []string{"PATH=" + f.bin + ":/usr/bin:/bin"}
			},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: promptBytes,
		},
		{
			name: "command searched past a file that cannot be executed",
			change: func(t *testing.T, f *fixture) {
				first := t.TempDir()
				writeFile(t, filepath.Join(first, "agent"), "not executable")
				t.Setenv("PATH", first+":"+f.bin+":/usr/bin:/bin")
			},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: promptBytes,
		},
		{
			name: "command in a relative PATH entry",
			change: func(t *testing.T, f *fixture) {
				t.Chdir(f.bin)
				t.Setenv("PATH", ":/usr/bin:/bin")
			},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: promptBytes,
		},
		{
			name: "command given as a path",
			change: func(t *testing.T, f *fixture) {
				t.Setenv("PATH", "/usr/bin:/bin")
				f.launch.Invocation.Argv = []string{filepath.Join(f.bin, "agent")}
			},
			wantEnv:   map[string]string{"LC_ALL": "C"},
			wantStdin: promptBytes,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.change(t, &f)
			want := environment(os.Environ())
			// A change of directory in the case has already set PWD.
			dir, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			want["SHLVL"], want["PWD"] = "5", dir
			delete(want, "OLDPWD")
			delete(want, "_")
			maps.Copy(want, environment(f.launch.Invocation.Env))
			maps.Copy(want, tc.wantEnv)
			engineEnv := os.Environ()

			agent, err := f.launch.Start()
			if err != nil {
				t.Fatal(err)
			}
			if err := agent.cmd.Wait(); err != nil {
				t.Fatalf("wait: %v; stderr: %s", err, readFile(t, f.launch.StderrPath))
			}

			argv := nulList(t, filepath.Join(f.record, "argv"))
			if !slices.Equal(argv, f.launch.Invocation.Argv[1:]) {
				t.Errorf("argv = %q, want %q", argv, f.launch.Invocation.Argv[1:])
			}

			pid := strconv.Itoa(agent.cmd.Process.Pid)
			for _, id := range []string{"pid", "pgid", "sid"} {
				if got := strings.TrimSpace(readFile(t, filepath.Join(f.record, id))); got != pid {
					t.Errorf("%s = %s, want %s: the agent leads its own session", id, got, pid)
				}
			}

			if got := readFile(t, filepath.Join(f.record, "stdin")); got != tc.wantStdin {
				t.Errorf("stdin = %q, want %q", got, tc.wantStdin)
			}

			entries := nulList(t, filepath.Join(f.record, "env"))
			got := environment(entries)
			if len(entries) != len(got) {
				t.Errorf("the environment repeats a name: %q", entries)
			}
			if !maps.Equal(got, want) {
				t.Errorf("env = %q, want %q", got, want)
			}
			if !slices.Equal(os.Environ(), engineEnv) {
				t.Error("the launch changed the environment of the engine")
			}

			if got := strings.TrimSpace(readFile(t, filepath.Join(f.record, "umask"))); got != "0077" {
				t.Errorf("umask = %s, want 0077", got)
			}

			for path, content := range map[string]string{
				f.launch.StdoutPath: "agent stdout",
				f.launch.StderrPath: "agent stderr",
			} {
				if got := readFile(t, path); got != content {
					t.Errorf("%s = %q, want %q", filepath.Base(path), got, content)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if mode := info.Mode().Perm(); mode != 0o600 {
					t.Errorf("%s has mode %o, want 600", filepath.Base(path), mode)
				}
			}
		})
	}
}

func TestLaunchScriptWithoutShebang(t *testing.T) {
	f := newFixture(t)
	script := filepath.Join(f.bin, "no-shebang")
	if err := os.WriteFile(script, []byte(`printf '%s|' "$@"; cat`+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.launch.Invocation.Argv = []string{"no-shebang", "one", "two words"}

	agent, err := f.launch.Start()
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.cmd.Wait(); err != nil {
		t.Fatalf("wait: %v; stderr: %s", err, readFile(t, f.launch.StderrPath))
	}

	if got, want := readFile(t, f.launch.StdoutPath), "one|two words|"+promptBytes; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestLaunchOpensTheStreamFilesWriteOnly(t *testing.T) {
	f := newFixture(t)
	// A fake CLI that fails unless its stdout and stderr are write-only. A
	// read-write descriptor opens fdinfo with an access-mode nibble of 2; a
	// write-only one with 1.
	script := filepath.Join(f.bin, "check-wo")
	check := `#!/bin/sh
for fd in 1 2; do
  flags=$(awk '/^flags:/{print $2}' /proc/self/fdinfo/"$fd")
  mode=$((flags & 3))
  [ "$mode" = 1 ] || exit 1
done
printf 'write-only'
`
	if err := os.WriteFile(script, []byte(check), 0o700); err != nil {
		t.Fatal(err)
	}
	f.launch.Invocation.Argv = []string{"check-wo"}

	agent, err := f.launch.Start()
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.cmd.Wait(); err != nil {
		t.Fatalf("wait: %v; stderr: %s", err, readFile(t, f.launch.StderrPath))
	}

	if got := readFile(t, f.launch.StdoutPath); got != "write-only" {
		t.Errorf("stdout = %q, want %q: the streams were not write-only", got, "write-only")
	}
}

func TestLaunchTruncatesTheStreamFiles(t *testing.T) {
	f := newFixture(t)
	writeFile(t, f.launch.StdoutPath, staleBytes)
	writeFile(t, f.launch.StderrPath, staleBytes)

	agent, err := f.launch.Start()
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.cmd.Wait(); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, f.launch.StdoutPath); got != "agent stdout" {
		t.Errorf("stdout = %q", got)
	}
	if got := readFile(t, f.launch.StderrPath); got != "agent stderr" {
		t.Errorf("stderr = %q", got)
	}
}

func TestLaunchFailures(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, f *fixture)
		// code is the exit code that the error names for a command that cannot be
		// executed, or 0 for a launch that fails before.
		code int
	}{
		{"empty argv", func(_ *testing.T, f *fixture) {
			f.launch.Invocation.Argv = nil
		}, 0},
		{"command not in the PATH", func(_ *testing.T, f *fixture) {
			f.launch.Invocation.Argv = []string{"no-such-agent"}
		}, 127},
		{"command path that does not exist", func(_ *testing.T, f *fixture) {
			f.launch.Invocation.Argv = []string{filepath.Join(f.bin, "no-such-agent")}
		}, 127},
		{"interpreter that does not exist", func(t *testing.T, f *fixture) {
			script := filepath.Join(f.bin, "bad-interpreter")
			if err := os.WriteFile(script, []byte("#!/nonexistent\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			f.launch.Invocation.Argv = []string{script}
		}, 127},
		{"command that cannot be executed", func(t *testing.T, f *fixture) {
			path := filepath.Join(f.bin, "plain-file")
			writeFile(t, path, "not executable")
			f.launch.Invocation.Argv = []string{path}
		}, 126},
		{"command in the PATH that cannot be executed", func(t *testing.T, f *fixture) {
			writeFile(t, filepath.Join(f.bin, "plain-file"), "not executable")
			f.launch.Invocation.Argv = []string{"plain-file"}
		}, 126},
		{"command that is a directory", func(_ *testing.T, f *fixture) {
			f.launch.Invocation.Argv = []string{f.bin}
		}, 126},
		{"missing prompt file", func(_ *testing.T, f *fixture) {
			f.launch.PromptPath += ".missing"
		}, 0},
		{"stdout cannot be created", func(_ *testing.T, f *fixture) {
			f.launch.StdoutPath = filepath.Join(f.bin, "missing", "1.out")
		}, 0},
		{"stderr cannot be created", func(_ *testing.T, f *fixture) {
			f.launch.StderrPath = filepath.Join(f.bin, "missing", "1.err")
		}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tc.change(t, &f)

			agent, err := f.launch.Start()
			if err == nil {
				_ = agent.cmd.Wait()
				t.Fatal("the launch succeeded")
			}
			var launch *LaunchError
			if !errors.As(err, &launch) {
				t.Errorf("error is a %T, want a *LaunchError", err)
			}
			if tc.code == 0 {
				if !strings.HasPrefix(err.Error(), "gubia: run: cannot launch the agent") {
					t.Errorf("error = %q", err)
				}
			} else {
				command := f.launch.Invocation.Argv[0]
				want := fmt.Sprintf("gubia: run: agent is not executable or not found (exit %d): "+
					"invocation CLI: %s — iteration stderr at %s", tc.code, command, f.launch.StderrPath)
				if err.Error() != want {
					t.Errorf("error = %q, want %q", err, want)
				}
				if got := readFile(t, f.launch.StdoutPath); got != "" {
					t.Errorf("stdout = %q, want it empty", got)
				}
				if got := readFile(t, f.launch.StderrPath); !strings.Contains(got, command) {
					t.Errorf("stderr = %q, want the cause", got)
				}
			}
			if _, err := os.Stat(f.record); !os.IsNotExist(err) {
				t.Errorf("an agent ran: stat %s: %v", f.record, err)
			}
		})
	}
}
