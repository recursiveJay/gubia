package plan

// Every `@test` case of tests/run_resolve_plan.bats, tests/run_export_env.bats,
// tests/run_prompt.bats and tests/run_locate_active_task.bats, with the Go test
// that covers it. Those files called bash functions and were deleted with the
// bash engine.
//
// tests/run_resolve_plan.bats:
//   - "relative plan inside the root resolves to absolute under the root"
//     is TestResolveInsideTheRoot "relative".
//   - "plan with .. that escapes the root dies with exit 2 even if the lexical prefix matches"
//     is TestResolveFailures "dot-dot that escapes".
//   - "plan with .. that falls inside the root passes the guard"
//     is TestResolveInsideTheRoot "dot-dot that stays inside".
//   - "plan with a nonexistent directory dies with exit 2 and its own message"
//     is TestResolveFailures "directory that does not exist".
//   - "absolute plan path inside the root also passes the guard"
//     is TestResolveInsideTheRoot "absolute".
//
// tests/run_export_env.bats:
//   - "exports absolute GUBIA_ROOT and GUBIA_PLAN relative to the root"
//     is TestResolveInsideTheRoot (the root and the relative form it returns)
//     and TestIterationExportsRootPlanAndState (internal/engine, the exports).
//   - "a real child process sees both variables with the same values"
//     is TestResolveAnchorsReachAChildProcess.
//   - "a plan with .. that stays inside exports the canonical relative form"
//     is TestResolveInsideTheRoot "dot-dot that stays inside".
//   - "exporting before resolving the plan dies with exit 2 and its own message"
//     pinned a bash-only call-order guard (a function had to run after
//     another); the engine resolves the plan before anything else, so the
//     behaviour it protected is TestRunSetupUsageErrors "plan path does not
//     resolve" (internal/engine).
//   - "neither variable enters state.env"
//     is TestIterationExportsRootPlanAndState.
//
// tests/run_prompt.bats:
//   - "the header is literally the fixed contract text"
//     is TestPromptHeaderIsTheFixedContractText.
//   - "the header does not interpolate the environment even when GUBIA_ROOT/GUBIA_PLAN are exported"
//     is TestPromptDoesNotInterpolateTheEnvironment.
//   - "the prompt is exactly header followed by the full plan content"
//     is TestPromptIsHeaderThenWholePlan "entries".
//   - "no truncation: plan lines far from the active task stay whole"
//     is TestPromptIsHeaderThenWholePlan "lines far from the active entry".
//   - "no concatenation: the task file content does not enter the prompt"
//     is TestPromptLeavesTaskFilesOut.
//
// tests/run_locate_active_task.bats: all 8 cases are dropped, because the bash
// engine located the active task but never used the result (dead code,
// vault/migration-go/ref/parity.md) and the Go engine has no such step:
//   - "plain link without indentation"
//   - "plain link with indentation before the checkbox"
//   - "link between angle brackets"
//   - "link with spaces around the path"
//   - "absolute link is preserved as-is"
//   - "first - [ ] after already-marked - [x] tasks is the one chosen"
//   - "no - [ ] in the plan returns exit 1 without setting run_active_task"
//   - "- [ ] without a link dies with exit 2 and its own message"

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gubia/internal/testenv"
)

// newScratch builds the tree that the resolution tests share and returns its
// physical path:
//
//	repo/plan/plan.md
//	repo/plan/sub/
//	repo/linked        -> ../outside
//	repo/plan/away.md  -> ../../outside/plan.md
//	repo/deep          -> plan/sub
//	outside/plan.md
//	outside/inner/
//	outside/back       -> ../repo/plan
//	repo-other/plan.md
//	alias              -> repo
func newScratch(t *testing.T) string {
	t.Helper()
	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"repo/plan/sub", "outside/inner", "repo-other"} {
		if err := os.MkdirAll(filepath.Join(scratch, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"repo/plan/plan.md", "outside/plan.md", "repo-other/plan.md"} {
		writeFile(t, filepath.Join(scratch, file))
	}
	for link, target := range map[string]string{
		"repo/linked":       "../outside",
		"repo/plan/away.md": "../../outside/plan.md",
		"repo/deep":         "plan/sub",
		"outside/back":      "../repo/plan",
		"alias":             "repo",
	} {
		symlink(t, target, filepath.Join(scratch, link))
	}
	return scratch
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("# Plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestResolveInsideTheRoot(t *testing.T) {
	testenv.Clear(t)
	scratch := newScratch(t)

	// In cwd, path and rel, "$S" stands for the scratch directory.
	tests := []struct {
		name string
		cwd  string
		path string
		rel  string
	}{
		{name: "relative", path: "plan/plan.md", rel: "plan/plan.md"},
		{name: "absolute", path: "$S/repo/plan/plan.md", rel: "plan/plan.md"},
		{name: "dot-dot that stays inside", path: "plan/../plan/plan.md", rel: "plan/plan.md"},
		{name: "plan at the root", cwd: "$S/repo/plan", path: "plan.md", rel: "plan.md"},
		{name: "nested", path: "./plan//sub/plan.md", rel: "plan/sub/plan.md"},
		{name: "trailing slash", path: "plan/plan.md/", rel: "plan/plan.md"},
		{name: "plan file that does not exist", path: "plan/absent.md", rel: "plan/absent.md"},
		{name: "base name that is dot-dot", path: "plan/sub/..", rel: "plan/sub/.."},
		{name: "empty path", path: "", rel: ""},
		{name: "plan file linked outside", path: "plan/away.md", rel: "plan/away.md"},
		{name: "symlinked directory", path: "deep/plan.md", rel: "plan/sub/plan.md"},
		{name: "symlinked working directory", cwd: "$S/alias", path: "plan/plan.md", rel: "plan/plan.md"},
		{name: "absolute through a symlink", path: "$S/alias/plan/plan.md", rel: "plan/plan.md"},
		{name: "outside directory linked back", path: "$S/outside/back/plan.md", rel: "plan/plan.md"},
		// ".." removes "linked" as written; the system would read it as the
		// parent of "outside".
		{name: "dot-dot after a symlink", path: "linked/../plan/plan.md", rel: "plan/plan.md"},
		// As written, "$S/repo/inner" does not exist, so the system reads it.
		{name: "fallback to the system reading", path: "linked/inner/../back/plan.md", rel: "plan/plan.md"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			expand := strings.NewReplacer("$S", scratch).Replace
			cwd := test.cwd
			if cwd == "" {
				cwd = "$S/repo"
			}
			t.Chdir(expand(cwd))

			got, err := Resolve(expand(test.path))
			if err != nil {
				t.Fatalf("Resolve(%q): %v", test.path, err)
			}
			root := scratch + "/repo"
			if cwd == "$S/repo/plan" {
				root += "/plan"
			}
			if got.Root != root {
				t.Errorf("Root = %q, want %q", got.Root, root)
			}
			if got.Rel() != test.rel {
				t.Errorf("Rel() = %q, want %q", got.Rel(), test.rel)
			}
			if want := root + "/" + test.rel; got.Path != want {
				t.Errorf("Path = %q, want %q", got.Path, want)
			}
		})
	}
}

func TestResolveFailures(t *testing.T) {
	testenv.Clear(t)
	scratch := newScratch(t)

	outside := func(resolved string) string {
		return "the plan (" + scratch + resolved + ") does not fall under the project root (" + scratch + "/repo)"
	}
	unresolved := func(path string) string {
		return "cannot resolve plan path: " + path
	}
	tests := []struct {
		name string
		path string
		want string
	}{
		{"absolute outside", scratch + "/outside/plan.md", outside("/outside/plan.md")},
		{"two leading slashes", "/" + scratch + "/repo/plan/plan.md", "the plan (/" + scratch +
			"/repo/plan/plan.md) does not fall under the project root (" + scratch + "/repo)"},
		{"relative outside", "../outside/plan.md", outside("/outside/plan.md")},
		{"dot-dot that escapes", "plan/../../outside/plan.md", outside("/outside/plan.md")},
		{"symlinked directory", "linked/plan.md", outside("/outside/plan.md")},
		{"sibling with the root as prefix", "../repo-other/plan.md", outside("/repo-other/plan.md")},
		{"the root itself", scratch + "/repo", outside("/repo")},
		{"directory that does not exist", "absent/plan.md", unresolved("absent/plan.md")},
		{"dot-dot after a missing directory", "absent/../plan/plan.md", unresolved("absent/../plan/plan.md")},
		{"dot-dot after a file", "plan/plan.md/../plan.md", unresolved("plan/plan.md/../plan.md")},
		{"file as directory", "plan/plan.md/plan.md", unresolved("plan/plan.md/plan.md")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(scratch + "/repo")

			got, err := Resolve(test.path)
			if err == nil {
				t.Fatalf("Resolve(%q) = %+v, want an error", test.path, got)
			}
			if err.Error() != test.want {
				t.Errorf("error = %q, want %q", err, test.want)
			}
		})
	}
}

func TestResolveDirectoryWithoutSearchPermission(t *testing.T) {
	testenv.Clear(t)
	if os.Geteuid() == 0 {
		t.Skip("root enters any directory")
	}
	scratch := newScratch(t)
	closed := scratch + "/repo/plan/sub"
	if err := os.Chmod(closed, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	t.Chdir(scratch + "/repo")

	if got, err := Resolve("plan/sub/plan.md"); err == nil {
		t.Errorf("Resolve = %+v, want an error", got)
	}
}

// The launch exports the anchors with os.Setenv; this pins that the values
// reach a child process as they are.
func TestResolveAnchorsReachAChildProcess(t *testing.T) {
	testenv.Clear(t)
	scratch := newScratch(t)
	t.Chdir(scratch + "/repo")

	got, err := Resolve("plan/../plan/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUBIA_ROOT", got.Root)
	t.Setenv("GUBIA_PLAN", got.Rel())

	out, err := exec.Command("sh", "-c", `printf '%s\n%s\n' "$GUBIA_ROOT" "$GUBIA_PLAN"`).Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := scratch + "/repo\nplan/plan.md\n"; string(out) != want {
		t.Errorf("child sees %q, want %q", out, want)
	}
}

func TestResolveDirAndBaseNames(t *testing.T) {
	testenv.Clear(t)

	paths := []string{
		"", ".", "..", "/", "//", "a", "a/", "a//", "/a", "//a", "a/b", "a//b",
		"a/b/", "/a/b", "a/..", "a/.", "../a", "./a", "a/b/../c",
	}
	for _, path := range paths {
		for command, got := range map[string]string{"dirname": dirName(path), "basename": baseName(path)} {
			out, err := exec.Command(command, "--", path).Output()
			if err != nil {
				t.Fatalf("%s %q: %v", command, path, err)
			}
			if want := strings.TrimSuffix(string(out), "\n"); got != want {
				t.Errorf("%s %q = %q, want %q", command, path, got, want)
			}
		}
	}
}

func TestStopFile(t *testing.T) {
	testenv.Clear(t)

	tests := []struct {
		name  string
		setup func(t *testing.T, repo string)
		want  bool
	}{
		{name: "absent", setup: func(*testing.T, string) {}},
		{name: "regular file", want: true, setup: func(t *testing.T, repo string) {
			writeFile(t, repo+"/plan/stop.md")
		}},
		{name: "empty file", want: true, setup: func(t *testing.T, repo string) {
			if err := os.WriteFile(repo+"/plan/stop.md", nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "link to a file", want: true, setup: func(t *testing.T, repo string) {
			symlink(t, "plan.md", repo+"/plan/stop.md")
		}},
		{name: "dangling link", setup: func(t *testing.T, repo string) {
			symlink(t, "absent", repo+"/plan/stop.md")
		}},
		{name: "directory", setup: func(t *testing.T, repo string) {
			if err := os.Mkdir(repo+"/plan/stop.md", 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "at the root, not next to the plan", setup: func(t *testing.T, repo string) {
			writeFile(t, repo+"/stop.md")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scratch := newScratch(t)
			repo := scratch + "/repo"
			t.Chdir(repo)
			resolved, err := Resolve("plan/plan.md")
			if err != nil {
				t.Fatal(err)
			}
			if want := repo + "/plan/stop.md"; resolved.StopFile() != want {
				t.Errorf("StopFile() = %q, want %q", resolved.StopFile(), want)
			}
			test.setup(t, repo)
			// The check does not depend on the working directory.
			t.Chdir(scratch)

			if got := resolved.StopRequested(); got != test.want {
				t.Errorf("StopRequested() = %t, want %t", got, test.want)
			}
		})
	}
}

// The file appears and disappears between two checks of the same plan.
func TestStopIsCheckedEachTime(t *testing.T) {
	testenv.Clear(t)
	scratch := newScratch(t)
	t.Chdir(scratch + "/repo")
	resolved, err := Resolve("plan/plan.md")
	if err != nil {
		t.Fatal(err)
	}

	if resolved.StopRequested() {
		t.Fatal("StopRequested() = true before the stop file exists")
	}
	writeFile(t, resolved.StopFile())
	if !resolved.StopRequested() {
		t.Fatal("StopRequested() = false with the stop file")
	}
	if err := os.Remove(resolved.StopFile()); err != nil {
		t.Fatal(err)
	}
	if resolved.StopRequested() {
		t.Fatal("StopRequested() = true after the stop file is removed")
	}
}
