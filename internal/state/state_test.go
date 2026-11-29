// Cases of tests/state_*.bats and tests/run_reload_state.bats that exercise
// the `run` loop's in-memory state (the streak sentinel, the model_index
// range guard against an active list, and `effort set`'s combined reset of
// both) rather than this package's file read/validate/write. They belong to
// task 06/07/08 (run loop and CLI), not here:
//   - tests/state_model_index.bats: all of `state_guard_model_index`'s
//     non-abortive cases ("out of range ... returns to 0", "within range is
//     preserved", "the out-of-range warning goes to stderr", "empty list
//     (length 0) also resets"); its two abortive validation cases
//     ("non-integer model_index", "negative model_index") ARE covered here,
//     by TestValidateRanges.
//   - tests/state_validate.bats: "out-of-range model_index guard of the
//     active list does not abort: resets to 0" (same `state_guard_model_index`
//     as above); its other three cases ARE covered here, by
//     TestValidateAcceptsDefaults/TestValidateRanges.
//   - tests/state_streak_reset.bats: all 6 cases (the streak sentinel is
//     `run` process memory, not a state.env key).
//   - tests/state_effort_switch_reset.bats: all 3 cases (`cmd_effort_set` is
//     a CLI command; they combine it with the streak sentinel and
//     `state_guard_model_index`).
//   - tests/run_reload_state.bats: all 4 cases (`run_reload_state` is the
//     run loop's per-iteration re-read, combining Read/Validate with the
//     streak sentinel and, in the last case, agent invocation).
package state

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
			want:    State{EffortLevel: "medium"},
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
// An empty value is the same error for every key but memory_max, whose empty
// line is valid.
func TestFixMissingStateKey(t *testing.T) {
	testenv.Clear(t)
	for _, key := range Keys {
		for _, variant := range []string{"absent line", "empty value"} {
			if key == "memory_max" && variant == "empty value" {
				continue
			}
			t.Run(key+"/"+variant, func(t *testing.T) {
				var content strings.Builder
				for _, line := range strings.SplitAfter(Defaults(), "\n") {
					if !strings.HasPrefix(line, key+"=") {
						content.WriteString(line)
					} else if variant == "empty value" {
						content.WriteString(key + "=\n")
					}
				}
				path := filepath.Join(t.TempDir(), "state.env")
				if err := os.WriteFile(path, []byte(content.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				s, err := Read(path)
				if err != nil {
					t.Fatalf("Read: %v", err)
				}
				err = Validate(path, s)
				if err == nil {
					t.Fatal("Validate: want error, got nil")
				}
				want := "gubia: " + path + ": missing key: " + key + " (corrupt file)"
				if err.Error() != want {
					t.Errorf("Validate() error = %q, want %q", err.Error(), want)
				}
			})
		}
	}
}

// TestFixLoopMaxLogs covers the parity fix: loop_max_logs must be an integer
// >= 1, instead of bash's bug of crashing with exit 1 on a non-numeric value
// and silently deleting every log on "0".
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
	cases := []string{"0", "-1", "abc", ""}
	for _, value := range cases {
		t.Run(value, func(t *testing.T) {
			s := validDefaults()
			s.LoopMaxLogs = value
			err := Validate("state.env", s)
			if err == nil {
				t.Fatalf("Validate(loop_max_logs=%q): want error, got nil", value)
			}
			var want string
			if value == "" {
				want = "gubia: state.env: missing key: loop_max_logs (corrupt file)"
			} else {
				want = "gubia: state.env: invalid value for loop_max_logs: " + value + " (expected: integer >= 1)"
			}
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
