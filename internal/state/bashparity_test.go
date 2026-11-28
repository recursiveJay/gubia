package state

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gubia/internal/testenv"
)

// TestReadMatchesBashEngine compares the six values Read returns against what
// the bash engine's state_read function exports, for a state.env with
// comments, quoted values, duplicates and unknown keys.
func TestReadMatchesBashEngine(t *testing.T) {
	testenv.Clear(t)
	engine, err := filepath.Abs("../../gubia")
	if err != nil {
		t.Fatal(err)
	}

	const content = "# a comment\n" +
		"junk\n" +
		"unknown_key=1\n" +
		`effort_level="high"` + "\n" +
		"effort_level=medium\n" +
		"fallback_list='default'\n" +
		"model_index=2\n" +
		"thinking=false\n" +
		"memory_max=4G\n" +
		"loop_max_logs=5\n"

	dir := t.TempDir()
	path := filepath.Join(dir, "state.env")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	want := bashRead(t, engine, path)
	if got != want {
		t.Errorf("Read() = %+v, the bash engine read %+v", got, want)
	}
}

// bashRead sources the gubia engine script (without running main, guarded by
// its own BASH_SOURCE check) and calls state_read over path, printing the six
// allowlisted keys.
func bashRead(t *testing.T, engine, path string) State {
	t.Helper()
	script := `source "$1"
state_read
printf '%s\n%s\n%s\n%s\n%s\n%s\n' \
  "${effort_level:-}" "${fallback_list:-}" "${model_index:-}" \
  "${thinking:-}" "${memory_max:-}" "${loop_max_logs:-}"
`
	command := exec.Command("bash", "-c", script, "bash", engine)
	command.Env = []string{"GUBIA_STATE_ENV=" + path, "PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", engine, err, output)
	}
	lines := splitLines(string(output))
	if len(lines) < 6 {
		t.Fatalf("expected 6 lines, got %q", output)
	}
	return State{
		EffortLevel:  lines[0],
		FallbackList: lines[1],
		ModelIndex:   lines[2],
		Thinking:     lines[3],
		MemoryMax:    lines[4],
		LoopMaxLogs:  lines[5],
	}
}
