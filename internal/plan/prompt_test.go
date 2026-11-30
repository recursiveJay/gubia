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

// The header is frozen literally: the contract text of
// vault/spec/engine.md § "Contract injected per iteration", byte for byte,
// with ${GUBIA_ROOT} and ${GUBIA_PLAN} as written. It is spelled out here
// instead of compared with a source file so that an accidental edit of the
// embedded text fails the test.
func TestPromptHeaderIsTheFixedContractText(t *testing.T) {
	testenv.Clear(t)
	want := "## Loop instructions\n" +
		"\n" +
		"Each iteration executes **one single** action and stops. Do not chain tasks.\n" +
		"\n" +
		"Your plan file is `${GUBIA_PLAN}`, relative to `${GUBIA_ROOT}`\n" +
		"(both variables are in your environment). Its content is pasted below. Links\n" +
		"that appear inside the plan are relative to the **plan's directory**, not to\n" +
		"your current working directory: always compose from `${GUBIA_ROOT}` before\n" +
		"opening anything.\n" +
		"\n" +
		"1. **Locate the next subtask**:\n" +
		"   - Walk the plan file top to bottom and find the first `- [ ]`.\n" +
		"   - Every plan entry links to a task file: open it and look inside for the\n" +
		"     first `- [ ]` subtask. There are no inline tasks in the plan.\n" +
		"   - If no `- [ ]` remains anywhere → create `stop.md` in the plan's\n" +
		"     directory, with a brief note (\"plan complete, no pending subtasks\") and\n" +
		"     **stop**. That file is the signal the engine uses to stop; without it\n" +
		"     the loop keeps iterating even when there's no work left.\n" +
		"2. **Execute that single subtask**:\n" +
		"   - Normal subtask: do it and mark it `[x]`.\n" +
		"   - `[judge]` subtask: invoke the `judge` skill on the repository, passing it\n" +
		"     the instructions from the task file. **Never skipped**: a `[judge]`\n" +
		"     always consumes its iteration, even if you think it's already been\n" +
		"     judged. If the `judge` skill isn't available in your harness, **stop**\n" +
		"     without marking anything: don't improvise it.\n" +
		"   - If the subtask consists of **adding** subtasks or creating a new task\n" +
		"     file: add them and **don't execute them**; creating tasks is the single\n" +
		"     action for the iteration.\n" +
		"   - **Exception (work already done)**: if while inspecting the subtask you\n" +
		"     discover it's already done, mark it `[x]` **naming concrete evidence on\n" +
		"     the same line** (path, command, or artifact that proves it) and\n" +
		"     continue with the next one in this same iteration. If you can't name\n" +
		"     concrete evidence, the exception doesn't apply and the subtask consumes\n" +
		"     the iteration normally. Maximum **3** consecutive skips: on the fourth,\n" +
		"     stop.\n" +
		"3. **Propagate upward**: after marking a subtask, if **all** of the task\n" +
		"   file's subtasks are `[x]`, also mark its entry in the plan.\n" +
		"4. **Success signal**: if and only if you completed the active subtask, end\n" +
		"   your output with a line that is exactly `SUBTASK_COMPLETED=true` (alone\n" +
		"   on its line). On failure, partial progress, or doubt, don't emit that\n" +
		"   token.\n" +
		"5. **Stop**. Don't look for the next subtask, don't chain iterations.\n"

	if contractHeader != want {
		t.Errorf("header differs from the fixed contract text:\ngot:\n%s\nwant:\n%s", contractHeader, want)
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
		{"only a newline", "\n"},
		{"no final newline", "# Plan\n- [ ] [Task 04](task/04.md)"},
		{"trailing blank lines", "# Plan\n\n\n\n"},
		{"trailing blanks without a final newline", "# Plan\n\n \t"},
		{"leading blank lines", "\n\n# Plan\n"},
		{"carriage returns", "# Plan\r\n- [ ] [Task 04](task/04.md)\r\n"},
		{"non-ASCII and bytes that are not text", "# Diseño\x00\xff\xfe\n"},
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
