package state

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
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
// any of the six keys missing (read as "") is exit 2 naming that key, instead
// of bash's bug of silently keeping the previous or environment value.
func TestFixMissingStateKey(t *testing.T) {
	testenv.Clear(t)
	for _, key := range Keys {
		t.Run(key, func(t *testing.T) {
			s := validDefaults()
			switch key {
			case "effort_level":
				s.EffortLevel = ""
			case "fallback_list":
				s.FallbackList = ""
			case "model_index":
				s.ModelIndex = ""
			case "thinking":
				s.Thinking = ""
			case "memory_max":
				s.MemoryMax = ""
			case "loop_max_logs":
				s.LoopMaxLogs = ""
			}
			err := Validate("state.env", s)
			if err == nil {
				t.Fatal("Validate: want error, got nil")
			}
			want := "gubia: state.env: missing key: " + key + " (corrupt file)"
			if err.Error() != want {
				t.Errorf("Validate() error = %q, want %q", err.Error(), want)
			}
		})
	}
}

// TestFixLoopMaxLogs covers the parity fix: loop_max_logs must be an integer
// >= 1, instead of bash's bug of crashing with exit 1 on a non-numeric value
// and silently deleting every log on "0".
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
