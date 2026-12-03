package state

// Every `@test` case of the six tests/state_*.bats files, with the Go test
// that covers it. Those files called bash functions and were deleted with the
// bash engine; they live in the package of the code they exercise.
//
// tests/state_read_no_exec.bats:
//   - "a \$(rm -rf ~) value in state.env stays literal and does not execute"
//     is TestReadNeverExecutesValues.
//
// tests/state_roundtrip.bats:
//   - "state_set persists the value: it is re-read from disk after writing"
//     is TestWriteThenReadRoundTrip.
//   - "state_set persists the value after reopening the file in a new process"
//     is TestWriteThenReadRoundTrip (Write then a fresh Read).
//
// tests/state_validate.bats:
//   - "valid effort_level (low|medium|high) does not abort"
//     is TestValidateAcceptsEveryValidEffortLevelAndThinking.
//   - "out-of-range effort_level aborts with exit 2 naming key and value"
//     is TestValidateRanges "bad effort_level".
//   - "valid thinking (true|false) does not abort"
//     is TestValidateAcceptsEveryValidEffortLevelAndThinking.
//   - "out-of-range thinking aborts with exit 2 naming key and value"
//     is TestValidateRanges "bad thinking".
//   - "out-of-range model_index guard of the active list does not abort: resets to 0"
//     is TestGuardModelIndex (internal/engine).
//
// tests/state_streak_reset.bats (all TestRotationStreakReset, internal/engine):
//   - "changing effort_level between re-reads resets the streak sentinel"
//     is "a level change ends the streak".
//   - "without an effort_level change the sentinel is preserved"
//     is "the same level keeps it".
//   - "the first read does not reset (there can be no prior streak)"
//     is "the first read ends nothing".
//   - "resetting once does not reset again without a second change"
//     is "only the first failure sets the index".
//   - "returning to the original level after a change also resets (level ≠ prev, not a fixed order)"
//     is "going back to a level is a change".
//   - "the sentinel is not persisted in state.env"
//     is TestEffortSwitchResetsModelIndexAndStreak (internal/engine), which
//     checks state.env keeps its 6 lines and holds no streak key.
//
// tests/state_effort_switch_reset.bats:
//   - "medium (list of 4) -> low (list of 3): model_index and streak are reset"
//     is TestEffortSwitchResetsModelIndexAndStreak "medium (4) to low (3)".
//   - "low (list of 3) -> high (list of 4): model_index and streak are reset"
//     is TestEffortSwitchResetsModelIndexAndStreak "low (3) to high (4)".
//   - "without a level change, a model_index out of the new list is not corrected on its own"
//     is TestRotationStreakReset "the same level keeps it" (the sentinel) and
//     TestGuardModelIndex "within the list of 4, the last index is used" (the
//     state is left untouched).
//
// tests/state_model_index.bats:
//   - "model_index out of range of the active list returns to 0 with a stderr warning and without aborting"
//     is TestGuardModelIndex "the length of the list of 3 falls back to 0".
//   - "model_index within range is preserved"
//     is TestGuardModelIndex "within the list of 4, the last index is used" and
//     "index 0 of the list of 3 is used".
//   - "the out-of-range warning goes to stderr"
//     is TestGuardModelIndex's warning assertion.
//   - "empty list (length 0) also resets"
//     is TestFixModelIndexRangeEmptyList (internal/engine), the listed fix: an
//     empty list exits 2 instead of resetting to 0.
//   - "non-integer model_index is still aborting validation (exit 2)"
//     is TestValidateRanges "non-numeric model_index".
//   - "negative model_index is also aborting validation (exit 2)"
//     is TestValidateRanges "negative model_index".

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"gubia/internal/testenv"
)

func TestEnsureCreatesDefaultsWhenMissing(t *testing.T) {
	testenv.Clear(t)
	dir := t.TempDir()
	path := filepath.Join(dir, ".gubia", "state.env")

	if err := Ensure(path); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != Defaults() {
		t.Errorf("content = %q, want %q", got, Defaults())
	}
}

func TestEnsureNeverTouchesExistingFile(t *testing.T) {
	testenv.Clear(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.env")
	const custom = "effort_level=high\n"
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Ensure(path); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != custom {
		t.Errorf("content = %q, want unchanged %q", got, custom)
	}
}

// TestParityEnsureSymlinkDotDot covers the parity fix: bash's state_ensure
// concatenates the path textually (`dirname --`), it does not resolve a ".."
// before the symlink is followed. With a symlink whose target is nested, the
// kernel and the text disagree on where "link/.." lands; filepath.Dir would
// mkdir the textual directory (a stray one) and then fail to write, because
// the kernel resolves the symlink first.
func TestParityEnsureSymlinkDotDot(t *testing.T) {
	testenv.Clear(t)
	dir := t.TempDir()
	// A nested target: "l" -> "deep/sub", so "l/.." is "deep", not dir.
	if err := os.MkdirAll(filepath.Join(dir, "deep", "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("deep/sub", filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}
	// "l/../new/state.env" names deep/new/state.env: the kernel follows the
	// symlink, steps up once to "deep", then descends into "new". Joined with
	// "+", not filepath.Join, which would clean the "l/.." away before the
	// symlink is ever followed.
	path := dir + "/l/../new/state.env"

	if err := Ensure(path); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile %s: %v", path, err)
	}
	if string(got) != Defaults() {
		t.Errorf("content = %q, want %q", got, Defaults())
	}
	// The file lands where the kernel resolves the path, with mode 0600 under
	// the lax umask.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %04o, want 0600", got)
	}
	// No stray file: filepath.Dir would have created dir/new and left it
	// behind; the textual directory must not exist at the root.
	if _, err := os.Stat(filepath.Join(dir, "new")); !os.IsNotExist(err) {
		t.Errorf("stray %s/new exists (or stat failed: %v), want absent", dir, err)
	}
}

func TestReadAllowlist(t *testing.T) {
	testenv.Clear(t)
	cases := []struct {
		name    string
		content string
		want    State
	}{
		{
			name:    "plain defaults",
			content: Defaults(),
			want: State{
				EffortLevel: "medium", FallbackList: "default", ModelIndex: "0",
				Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
			},
		},
		{
			name: "comments and unknown keys are discarded",
			content: "# a comment\n" +
				"junk\n" +
				"unknown_key=1\n" +
				"effort_level=low\n" +
				"fallback_list=default\n" +
				"model_index=2\n" +
				"thinking=false\n" +
				"memory_max=4G\n" +
				"loop_max_logs=5\n",
			want: State{
				EffortLevel: "low", FallbackList: "default", ModelIndex: "2",
				Thinking: "false", MemoryMax: "4G", LoopMaxLogs: "5",
			},
		},
		{
			name: "double and single quoted values are stripped",
			content: `effort_level="high"` + "\n" +
				`fallback_list='default'` + "\n" +
				"model_index=0\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20\n",
			want: State{
				EffortLevel: "high", FallbackList: "default", ModelIndex: "0",
				Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
			},
		},
		{
			name: "a lone quote character is left as-is",
			content: `effort_level="` + "\n" +
				"fallback_list=default\n" +
				"model_index=0\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20\n",
			want: State{
				EffortLevel: `"`, FallbackList: "default", ModelIndex: "0",
				Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
			},
		},
		{
			name: "last duplicate wins",
			content: "effort_level=low\n" +
				"effort_level=high\n" +
				"fallback_list=default\n" +
				"model_index=0\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20\n",
			want: State{
				EffortLevel: "high", FallbackList: "default", ModelIndex: "0",
				Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
			},
		},
		{
			name: "an unterminated last line is still read",
			content: "effort_level=low\n" +
				"fallback_list=default\n" +
				"model_index=0\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20",
			want: State{
				EffortLevel: "low", FallbackList: "default", ModelIndex: "0",
				Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
			},
		},
		{
			name:    "missing keys read as empty",
			content: "effort_level=medium\n",
			want: State{
				EffortLevel: "medium",
				Absent:      [6]bool{false, true, true, true, true, true},
			},
		},
		{
			// tests/state_read_no_exec.bats: bash's state_read uses
			// `printf -v` instead of `source`, so a `$(...)` value never
			// runs. Read never execs a shell at all, so this is
			// trivially true, but the case is kept to document the
			// bash behaviour it mirrors: the value must stay literal.
			name: "a command substitution value stays literal",
			content: "effort_level=medium\n" +
				"fallback_list=$(rm -rf ~)\n" +
				"model_index=0\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20\n",
			want: State{
				EffortLevel: "medium", FallbackList: "$(rm -rf ~)", ModelIndex: "0",
				Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "state.env")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := Read(path)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if got != tc.want {
				t.Errorf("Read() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestReadNeverExecutesValues covers tests/state_read_no_exec.bats: a command
// substitution that would remove a file stays literal, and the file survives.
func TestReadNeverExecutesValues(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	sentinel := filepath.Join(t.TempDir(), "sentinel")
	if err := os.WriteFile(sentinel, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	value := "$(rm -f " + sentinel + ")"
	path := filepath.Join(t.TempDir(), "state.env")
	content := strings.Replace(Defaults(), "fallback_list=default", "fallback_list="+value, 1)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if got.FallbackList != value {
		t.Errorf("FallbackList = %q, want %q", got.FallbackList, value)
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Errorf("the sentinel did not survive: %v", err)
	}
}

func validDefaults() State {
	return State{
		EffortLevel: "medium", FallbackList: "default", ModelIndex: "0",
		Thinking: "true", MemoryMax: "8G", LoopMaxLogs: "20",
	}
}

func TestValidateAcceptsDefaults(t *testing.T) {
	testenv.Clear(t)
	if err := Validate("state.env", validDefaults()); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// TestValidateAcceptsEveryValidEffortLevelAndThinking covers
// tests/state_validate.bats's "valid effort_level (low|medium|high) does not
// abort" and "valid thinking (true|false) does not abort": every accepted
// value of the two enums, not just the defaults' medium/true.
func TestValidateAcceptsEveryValidEffortLevelAndThinking(t *testing.T) {
	testenv.Clear(t)
	for _, level := range []string{"low", "medium", "high"} {
		for _, thinking := range []string{"true", "false"} {
			s := validDefaults()
			s.EffortLevel = level
			s.Thinking = thinking
			if err := Validate("state.env", s); err != nil {
				t.Errorf("Validate(effort_level=%s, thinking=%s): %v", level, thinking, err)
			}
		}
	}
}

func TestValidateRanges(t *testing.T) {
	testenv.Clear(t)
	cases := []struct {
		name    string
		mutate  func(s State) State
		wantMsg string
	}{
		{
			name:    "bad effort_level",
			mutate:  func(s State) State { s.EffortLevel = "extreme"; return s },
			wantMsg: "gubia: state.env: invalid value for effort_level: extreme (expected: low|medium|high)",
		},
		{
			name:    "bad thinking",
			mutate:  func(s State) State { s.Thinking = "yes"; return s },
			wantMsg: "gubia: state.env: invalid value for thinking: yes (expected: true|false)",
		},
		{
			name:    "non-numeric model_index",
			mutate:  func(s State) State { s.ModelIndex = "one"; return s },
			wantMsg: "gubia: state.env: invalid value for model_index: one (expected: integer >= 0)",
		},
		{
			name:    "negative model_index",
			mutate:  func(s State) State { s.ModelIndex = "-1"; return s },
			wantMsg: "gubia: state.env: invalid value for model_index: -1 (expected: integer >= 0)",
		},
		{
			name:    "empty fallback_list",
			mutate:  func(s State) State { s.FallbackList = ""; return s },
			wantMsg: "gubia: state.env: invalid value for fallback_list:  (expected: default)",
		},
		{
			name:    "wrong fallback_list",
			mutate:  func(s State) State { s.FallbackList = "custom"; return s },
			wantMsg: "gubia: state.env: invalid value for fallback_list: custom (expected: default)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate("state.env", tc.mutate(validDefaults()))
			if err == nil {
				t.Fatal("Validate: want error, got nil")
			}
			if err.Error() != tc.wantMsg {
				t.Errorf("Validate() error = %q, want %q", err.Error(), tc.wantMsg)
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Errorf("error is not *ValidationError: %T", err)
			}
		})
	}
}

// TestFixMissingStateKey covers the parity fix: each read starts empty, and
// any of the six keys without a line in the file is exit 2 naming that key,
// instead of bash's bug of silently keeping the previous or environment value.
func TestFixMissingStateKey(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	for _, key := range Keys {
		t.Run(key, func(t *testing.T) {
			err := validateWithLine(t, key, "")
			want := "missing key: " + key + " (corrupt file)"
			if err == nil || !strings.HasSuffix(err.Error(), "/state.env: "+want) {
				t.Errorf("Validate() error = %v, want %q", err, want)
			}
		})
	}
}

// TestParityEmptyStateValue covers parity with the bash engine on a line with an
// empty value, which is not an absent key: the three keys that bash checks are
// out of range. fallback_list is the deliberate difference (ref/parity.md): the
// run rejects an empty value with exit 2, where bash's run does not check it.
// An empty loop_max_logs is TestFixLoopMaxLogs, an empty memory_max is
// TestParityEmptyMemoryMax.
func TestParityEmptyStateValue(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	for key, expected := range map[string]string{
		"effort_level":  "low|medium|high",
		"fallback_list": "default",
		"model_index":   "integer >= 0",
		"thinking":      "true|false",
	} {
		t.Run(key, func(t *testing.T) {
			err := validateWithLine(t, key, key+"=\n")
			want := "invalid value for " + key + ":  (expected: " + expected + ")"
			if err == nil || !strings.HasSuffix(err.Error(), "/state.env: "+want) {
				t.Errorf("Validate() error = %v, want %q", err, want)
			}
		})
	}
}

// validateWithLine reads and validates the default state with the line of key
// replaced by line.
func validateWithLine(t *testing.T, key, line string) error {
	t.Helper()
	var content strings.Builder
	for _, old := range strings.SplitAfter(Defaults(), "\n") {
		if strings.HasPrefix(old, key+"=") {
			old = line
		}
		content.WriteString(old)
	}
	path := filepath.Join(t.TempDir(), "state.env")
	if err := os.WriteFile(path, []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return Validate(path, s)
}

// TestParityEmptyMemoryMax covers parity with the bash engine on memory_max:
// an empty value is valid and means no memory limit, while a file without the
// line is still a corrupt file.
func TestParityEmptyMemoryMax(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	cases := []struct {
		name    string
		line    string
		missing bool
	}{
		{name: "empty value", line: "memory_max=\n"},
		{name: "empty double quotes", line: `memory_max=""` + "\n"},
		{name: "empty single quotes", line: "memory_max=''\n"},
		{name: "absent line", line: "", missing: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := strings.Replace(Defaults(), "memory_max=8G\n", c.line, 1)
			path := filepath.Join(t.TempDir(), "state.env")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := Read(path)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if s.MemoryMax != "" {
				t.Errorf("MemoryMax = %q, want empty", s.MemoryMax)
			}
			err = Validate(path, s)
			if !c.missing {
				if err != nil {
					t.Errorf("Validate: %v, want nil", err)
				}
				return
			}
			// ValidationError is the class the caller maps to exit 2.
			var invalid *ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("Validate() error = %v, want a *ValidationError", err)
			}
			want := "gubia: " + path + ": missing key: memory_max (corrupt file)"
			if err.Error() != want {
				t.Errorf("Validate() error = %q, want %q", err.Error(), want)
			}
		})
	}
}

// TestParityStatePermissions covers parity with the bash engine's `umask 077`:
// the directory and the file Ensure creates are private to the owner, also
// when the caller's umask would let others read them.
func TestParityStatePermissions(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	// The umask belongs to the process: this test cannot be parallel, which
	// testenv.Clear already enforces.
	previous := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(previous) })

	dir := filepath.Join(t.TempDir(), ".gubia")
	path := filepath.Join(dir, "state.env")
	if err := Ensure(path); err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	for _, c := range []struct {
		path string
		want os.FileMode
	}{
		{path: dir, want: 0o700},
		{path: path, want: 0o600},
	} {
		info, err := os.Stat(c.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != c.want {
			t.Errorf("%s: mode = %04o, want %04o", c.path, got, c.want)
		}
	}
}

func TestFixLoopMaxLogs(t *testing.T) {
	testenv.Clear(t)
	// The last two wrap around to a negative number and to 0.
	cases := []string{"0", "-1", "abc", "", "9223372036854775808", "18446744073709551616"}
	for _, value := range cases {
		t.Run(value, func(t *testing.T) {
			s := validDefaults()
			s.LoopMaxLogs = value
			err := Validate("state.env", s)
			if err == nil {
				t.Fatalf("Validate(loop_max_logs=%q): want error, got nil", value)
			}
			want := "gubia: state.env: invalid value for loop_max_logs: " + value + " (expected: integer >= 1)"
			if err.Error() != want {
				t.Errorf("Validate() error = %q, want %q", err.Error(), want)
			}
		})
	}
}

func TestWriteReplacesOnlyTargetKeyLine(t *testing.T) {
	testenv.Clear(t)
	cases := []struct {
		name    string
		content string
		key     string
		value   string
		want    string
	}{
		{
			name: "other bytes unchanged, including comments and unknown keys",
			content: "# a comment\n" +
				"unknown_key=1\n" +
				"effort_level=medium\n" +
				"fallback_list=default\n" +
				"model_index=0\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20\n",
			key:   "model_index",
			value: "2",
			want: "# a comment\n" +
				"unknown_key=1\n" +
				"effort_level=medium\n" +
				"fallback_list=default\n" +
				"model_index=2\n" +
				"thinking=true\n" +
				"memory_max=8G\n" +
				"loop_max_logs=20\n",
		},
		{
			name:    "a missing final newline is preserved",
			content: "effort_level=medium\nmodel_index=0",
			key:     "model_index",
			value:   "3",
			want:    "effort_level=medium\nmodel_index=3",
		},
		{
			name:    "a missing final newline is preserved writing another key",
			content: "effort_level=medium\nmodel_index=0",
			key:     "effort_level",
			value:   "high",
			want:    "effort_level=high\nmodel_index=0",
		},
		{
			name:    "every duplicate line of the key is replaced, bash sed semantics",
			content: "model_index=0\nmodel_index=1\n",
			key:     "model_index",
			value:   "9",
			want:    "model_index=9\nmodel_index=9\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "state.env")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := Write(path, tc.key, tc.value); err != nil {
				t.Fatalf("Write: %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, []byte(tc.want)) {
				t.Errorf("content = %q, want %q", got, tc.want)
			}
		})
	}
}

// A file that cannot be read has no line for the key, as for the `grep` of the
// bash engine: the same error as a missing key.
func TestWriteErrorsOnUnreadableFile(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "state.env")

	err := Write(path, "model_index", "1")

	var corrupt *ValidationError
	if !errors.As(err, &corrupt) {
		t.Fatalf("Write() error = %v, want a *ValidationError", err)
	}
	if want := "gubia: " + path + ": missing key: model_index (corrupt file)"; err.Error() != want {
		t.Errorf("Write() error = %q, want %q", err.Error(), want)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Write created the file: %v", err)
	}
}

func TestWriteErrorsOnMissingKey(t *testing.T) {
	testenv.Clear(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.env")
	content := "effort_level=medium\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Write(path, "model_index", "1")
	if err == nil {
		t.Fatal("Write: want error, got nil")
	}
	want := "gubia: " + path + ": missing key: model_index (corrupt file)"
	if err.Error() != want {
		t.Errorf("Write() error = %q, want %q", err.Error(), want)
	}
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Errorf("error is not *ValidationError: %T", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != content {
		t.Errorf("content changed after a failed Write: got %q, want unchanged %q", got, content)
	}
}

// TestParityWriteReplacesFile covers parity with the `sed -i` of the bash
// engine: the new content comes in a new file that takes the place of the path.
func TestParityWriteReplacesFile(t *testing.T) {
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	// write returns the path of a default state, in a directory of its own.
	write := func(t *testing.T) string {
		path := filepath.Join(t.TempDir(), "state.env")
		if err := os.WriteFile(path, []byte(Defaults()), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	assertFile := func(t *testing.T, path, content string, mode os.FileMode) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != content {
			t.Errorf("%s = %q, want %q", path, got, content)
		}
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != mode {
			t.Errorf("%s: mode = %v, want %v", path, info.Mode(), mode)
		}
	}
	assertAlone := func(t *testing.T, path string) {
		t.Helper()
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 {
			t.Errorf("entries = %v, want only the state", entries)
		}
	}
	rotated := strings.Replace(Defaults(), "model_index=0", "model_index=1", 1)

	for _, mode := range []os.FileMode{0o400, 0o644} {
		t.Run("keeps the mode "+mode.String(), func(t *testing.T) {
			path := write(t)
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			if err := Write(path, "model_index", "1"); err != nil {
				t.Fatalf("Write: %v", err)
			}
			assertFile(t, path, rotated, mode)
			assertAlone(t, path)
		})
	}
	t.Run("a symlink becomes a regular file", func(t *testing.T) {
		target := write(t)
		link := filepath.Join(t.TempDir(), "state.env")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if err := Write(link, "model_index", "1"); err != nil {
			t.Fatalf("Write: %v", err)
		}
		assertFile(t, link, rotated, 0o600)
		assertFile(t, target, Defaults(), 0o600)
	})
	t.Run("a dot dot after a symlink", func(t *testing.T) {
		path := write(t)
		sub := filepath.Join(filepath.Dir(path), "sub")
		if err := os.Mkdir(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(sub, link); err != nil {
			t.Fatal(err)
		}
		if err := Write(link+"/../state.env", "model_index", "1"); err != nil {
			t.Fatalf("Write: %v", err)
		}
		assertFile(t, path, rotated, 0o600)
	})
	t.Run("a directory that takes no new file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes into a read-only directory")
		}
		path := write(t)
		dir := filepath.Dir(path)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		err := Write(path, "model_index", "1")

		var replace *ReplaceError
		if !errors.As(err, &replace) {
			t.Fatalf("Write() error = %v, want a *ReplaceError", err)
		}
		if want := "cannot write " + path + ": permission denied"; err.Error() != want {
			t.Errorf("Write() error = %q, want %q", err.Error(), want)
		}
		assertFile(t, path, Defaults(), 0o600)
	})
}

// TestWriteThenReadRoundTrip covers tests/state_roundtrip.bats: a value
// written with Write is picked up both on disk and by a fresh Read of the
// file, matching state_set persisting before state_read re-reads from
// scratch (no `source`, no process-local caching).
func TestWriteThenReadRoundTrip(t *testing.T) {
	testenv.Clear(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.env")
	if err := os.WriteFile(path, []byte(Defaults()), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Write(path, "loop_max_logs", "42"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := Write(path, "memory_max", "4G"); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.LoopMaxLogs != "42" {
		t.Errorf("LoopMaxLogs = %q, want %q", got.LoopMaxLogs, "42")
	}
	if got.MemoryMax != "4G" {
		t.Errorf("MemoryMax = %q, want %q", got.MemoryMax, "4G")
	}
}

func TestRotateModelIndexWrapsAroundTheList(t *testing.T) {
	testenv.Clear(t)
	cases := []struct {
		name       string
		modelIndex int
		activeLen  int
		want       int
	}{
		{name: "advances by one within range", modelIndex: 0, activeLen: 4, want: 1},
		{name: "wraps from the last index back to 0", modelIndex: 3, activeLen: 4, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "state.env")
			content := "effort_level=medium\nmodel_index=" + strconv.Itoa(tc.modelIndex) + "\n"
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			got, err := RotateModelIndex(path, tc.modelIndex, tc.activeLen, &stderr)
			if err != nil {
				t.Fatalf("RotateModelIndex: %v", err)
			}
			if got != tc.want {
				t.Errorf("RotateModelIndex() = %d, want %d", got, tc.want)
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			s, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			if s.ModelIndex != strconv.Itoa(tc.want) {
				t.Errorf("persisted model_index = %q, want %q", s.ModelIndex, strconv.Itoa(tc.want))
			}
		})
	}
}

// TestRotateModelIndexDegenerateList covers the bash engine's
// state_rotate_model_index guard against an empty active list: resets to 0
// without rotating (no division by zero), warning instead of aborting.
func TestRotateModelIndexDegenerateList(t *testing.T) {
	testenv.Clear(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.env")
	content := "effort_level=medium\nmodel_index=5\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	got, err := RotateModelIndex(path, 5, 0, &stderr)
	if err != nil {
		t.Fatalf("RotateModelIndex: %v", err)
	}
	if got != 0 {
		t.Errorf("RotateModelIndex() = %d, want 0", got)
	}
	want := "gubia: " + path + ": empty active list (length 0); model_index set to 0 without rotating\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
	s, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.ModelIndex != "0" {
		t.Errorf("persisted model_index = %q, want %q", s.ModelIndex, "0")
	}
}
