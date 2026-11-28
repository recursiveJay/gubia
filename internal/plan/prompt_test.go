package plan

import (
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// resolvePlan resolves plan/plan.md in an empty repo, which becomes the working
// directory. The plan file is left to the caller.
func resolvePlan(t *testing.T) Plan {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("plan/task", 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := Resolve("plan/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func writePlan(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPromptHeaderIsTheOneInGubia(t *testing.T) {
	testenv.Clear(t)
	source, err := os.ReadFile("../../gubia")
	if err != nil {
		t.Fatal(err)
	}
	_, body, found := strings.Cut(string(source), "\nrun_contract_header() {\n  cat <<'EOF'\n")
	if !found {
		t.Fatal("gubia has no run_contract_header heredoc")
	}
	want, _, found := strings.Cut(body, "\nEOF\n")
	if !found {
		t.Fatal("the run_contract_header heredoc does not end")
	}
	// The heredoc ends its last line with a newline.
	want += "\n"

	if contractHeader != want {
		t.Errorf("header differs from the one in gubia:\ngot:\n%s\nwant:\n%s", contractHeader, want)
	}
}

func TestPromptIsHeaderThenWholePlan(t *testing.T) {
	testenv.Clear(t)

	var filler strings.Builder
	for i := range 200 {
		filler.WriteString("## Filler section " + strconv.Itoa(i+1) + "\n")
	}
	tests := []struct {
		name    string
		content string
	}{
		{"entries", "# Plan\n\n## Tasks\n- [ ] [Task 04](task/04.md)\n- [x] [Task 03](task/03.md)\n"},
		{"lines far from the active entry", filler.String() +
			"- [ ] [Task 04](task/04.md)\n- [x] [old task](task/old.md)\n"},
		{"empty", ""},
		{"no final newline", "# Plan\n- [ ] [Task 04](task/04.md)"},
		{"trailing blank lines", "# Plan\n\n\n\n"},
		{"leading blank lines", "\n\n# Plan\n"},
		{"carriage returns", "# Plan\r\n- [ ] [Task 04](task/04.md)\r\n"},
		{"bytes that are not text", "# Plan\x00\xff\xfe\n"},
		{"text that looks like a variable", "${GUBIA_ROOT} $(pwd) `pwd` %s\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolved := resolvePlan(t)
			writePlan(t, resolved.Path, test.content)

			got, err := resolved.Prompt()
			if err != nil {
				t.Fatal(err)
			}
			if want := contractHeader + test.content; string(got) != want {
				t.Errorf("Prompt() = %q, want %q", got, want)
			}
		})
	}
}

func TestPromptDoesNotInterpolateTheEnvironment(t *testing.T) {
	testenv.Clear(t)
	resolved := resolvePlan(t)
	writePlan(t, resolved.Path, "# Plan\n")
	t.Setenv("GUBIA_ROOT", resolved.Root)
	t.Setenv("GUBIA_PLAN", resolved.Rel())

	got, err := resolved.Prompt()
	if err != nil {
		t.Fatal(err)
	}
	for _, literal := range []string{"`${GUBIA_ROOT}`", "`${GUBIA_PLAN}`"} {
		if !strings.Contains(string(got), literal) {
			t.Errorf("the prompt does not hold %s as written", literal)
		}
	}
	if strings.Contains(string(got), resolved.Root) {
		t.Errorf("the prompt holds the root %q", resolved.Root)
	}
}

func TestPromptLeavesTaskFilesOut(t *testing.T) {
	testenv.Clear(t)
	resolved := resolvePlan(t)
	writePlan(t, "plan/task/04.md", "SECRET_TASK_CONTENT\n")
	writePlan(t, resolved.Path, "- [ ] [Task 04](task/04.md)\n")

	got, err := resolved.Prompt()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "SECRET_TASK_CONTENT") {
		t.Error("the prompt holds the content of the task file")
	}
	if !strings.Contains(string(got), "task/04.md") {
		t.Error("the prompt does not hold the link of the plan")
	}
}

// The plan changes between two iterations, from another working directory.
func TestPromptReadsThePlanEachTime(t *testing.T) {
	testenv.Clear(t)
	resolved := resolvePlan(t)
	writePlan(t, resolved.Path, "- [ ] first\n")
	t.Chdir(t.TempDir())

	for _, content := range []string{"- [ ] first\n", "- [x] first\n"} {
		writePlan(t, resolved.Path, content)
		got, err := resolved.Prompt()
		if err != nil {
			t.Fatal(err)
		}
		if want := contractHeader + content; string(got) != want {
			t.Errorf("Prompt() = %q, want %q", got, want)
		}
	}
}

func TestPromptFailsOnAnUnreadablePlan(t *testing.T) {
	testenv.Clear(t)

	tests := []struct {
		name  string
		setup func(t *testing.T, path string)
		want  error
	}{
		{name: "absent", want: fs.ErrNotExist, setup: func(*testing.T, string) {}},
		{name: "dangling link", want: fs.ErrNotExist, setup: func(t *testing.T, path string) {
			symlink(t, "absent", path)
		}},
		{name: "directory", setup: func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "no read permission", want: fs.ErrPermission, setup: func(t *testing.T, path string) {
			if os.Geteuid() == 0 {
				t.Skip("root reads any file")
			}
			writePlan(t, path, "# Plan\n")
			if err := os.Chmod(path, 0o200); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolved := resolvePlan(t)
			test.setup(t, resolved.Path)

			got, err := resolved.Prompt()
			if err == nil {
				t.Fatalf("Prompt() = %q, want an error", got)
			}
			if got != nil {
				t.Errorf("Prompt() = %q with an error, want nil", got)
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("error = %v, want %v", err, test.want)
			}
			if !strings.HasPrefix(err.Error(), "cannot read the plan: ") ||
				!strings.Contains(err.Error(), resolved.Path) {
				t.Errorf("error = %q, want it to name the plan", err)
			}
		})
	}
}
