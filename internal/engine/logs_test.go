package engine

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gubia/internal/testenv"
)

// logsDir returns an empty temporary logs directory.
func logsDir(t *testing.T) string {
	t.Helper()
	testenv.Clear(t)
	t.Setenv("HOME", t.TempDir())
	return t.TempDir()
}

// makeLogSet writes the four files of the log set of prefix and sets the
// modification time of its prompt file, the only one that dates the set.
func makeLogSet(t *testing.T, dir, prefix string, modified time.Time) {
	t.Helper()
	for _, suffix := range []string{"prompt", "out", "err", "console"} {
		writeFile(t, dir+"/"+prefix+"."+suffix, "")
	}
	if err := os.Chtimes(dir+"/"+prefix+".prompt", modified, modified); err != nil {
		t.Fatal(err)
	}
}

// setFiles returns the names of the four files of the set of each prefix.
func setFiles(prefixes ...string) []string {
	var names []string
	for _, prefix := range prefixes {
		for _, suffix := range []string{"prompt", "out", "err", "console"} {
			names = append(names, prefix+"."+suffix)
		}
	}
	return names
}

func assertEntries(t *testing.T, dir string, want []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(entries))
	for i, entry := range entries {
		got[i] = entry.Name()
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("entries of the logs directory:\n got %s\nwant %s", strings.Join(got, " "), strings.Join(want, " "))
	}
}

// The limits are the decimal numbers that each value reads as.
func TestLogsLimit(t *testing.T) {
	tests := []struct {
		value string
		keep  int
		ok    bool
	}{
		{value: "1", keep: 1, ok: true},
		{value: "20", keep: 20, ok: true},
		{value: "010", keep: 10, ok: true},
		{value: "0010", keep: 10, ok: true},
		{value: "08", keep: 8, ok: true},
		{value: "019", keep: 19, ok: true},
		{value: "18446744073709551618", keep: 2, ok: true},
		// 2^64, which wraps around to 0.
		{value: "18446744073709551616"},
		// Leading zeros do not change a number too large for 64 bits.
		{value: "0018446744073709551618", keep: 2, ok: true},
	}
	for _, test := range tests {
		keep, ok := logLimit(test.value)
		if ok != test.ok || ok && keep != test.keep {
			t.Errorf("logLimit(%q) = %d, %t, want %d, %t", test.value, keep, ok, test.keep, test.ok)
		}
	}
}

// The five `@test` cases of tests/run_prune_logs.bats, deleted with the bash
// engine:
//   - "retains the loop_max_logs most-recent sets and prunes the rest atomically"
//     is "keeps the most recent sets whole".
//   - "orders by mtime not numeric prefix: older higher-numbered set is pruned"
//     is "orders by time and not by number".
//   - "leaves unrelated non-log files untouched" is "leaves unrelated files".
//   - "no-op when the set count is at or below the limit" is "does nothing at
//     the limit".
//   - "no-op on a missing logs directory" is TestLogsPruneNeverFails "missing
//     directory".
func TestLogsPrune(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 9, 18, hour, 0, 0, 0, time.UTC) }
	tests := []struct {
		name string
		keep int
		sets map[string]time.Time
		// extra names files that belong to no set.
		extra []string
		want  []string
	}{
		{
			name: "keeps the most recent sets whole",
			keep: 2,
			sets: map[string]time.Time{"1": at(10), "2": at(11), "3": at(12), "4": at(13)},
			want: setFiles("3", "4"),
		},
		{
			name: "orders by time and not by number",
			keep: 2,
			sets: map[string]time.Time{"10": at(9), "2": at(10), "1": at(11)},
			want: setFiles("1", "2"),
		},
		{
			name:  "leaves unrelated files",
			keep:  1,
			sets:  map[string]time.Time{"1": at(10), "2": at(11)},
			extra: []string{".gitkeep", "notes.txt", "1.log", "a.prompt", "a.out", "-1.prompt", "1a.prompt", ".prompt", "3.out"},
			want: append(setFiles("2"),
				".gitkeep", "notes.txt", "1.log", "a.prompt", "a.out", "-1.prompt", "1a.prompt", ".prompt", "3.out"),
		},
		{
			name: "does nothing at the limit",
			keep: 3,
			sets: map[string]time.Time{"1": at(10), "2": at(11), "3": at(12)},
			want: setFiles("1", "2", "3"),
		},
		{
			name: "keeps the current set alone",
			keep: 1,
			sets: map[string]time.Time{"1": at(10), "2": at(11)},
			want: setFiles("2"),
		},
		// The order of `sort -rn` on "<seconds>\t<prefix>" lines.
		{
			name: "breaks a tie by the prefix as text",
			keep: 2,
			sets: map[string]time.Time{"9": at(10), "10": at(10), "1": at(10)},
			want: setFiles("9", "10"),
		},
		{
			name: "ignores the fraction of a second",
			keep: 1,
			sets: map[string]time.Time{"2": at(10), "1": at(10).Add(900 * time.Millisecond)},
			want: setFiles("2"),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := logsDir(t)
			for prefix, modified := range test.sets {
				makeLogSet(t, dir, prefix, modified)
			}
			for _, name := range test.extra {
				writeFile(t, dir+"/"+name, "")
			}
			pruneLogs(dir, test.keep)
			assertEntries(t, dir, test.want)
		})
	}
}

func TestLogsPruneSymlinkTime(t *testing.T) {
	dir := logsDir(t)
	// The link is newer than every set, and its target older.
	target := t.TempDir() + "/prompt"
	writeFile(t, target, "")
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}
	makeLogSet(t, dir, "1", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	if err := os.Symlink(target, dir+"/2.prompt"); err != nil {
		t.Fatal(err)
	}
	pruneLogs(dir, 1)
	assertEntries(t, dir, []string{"2.prompt"})
	if _, err := os.Stat(target); err != nil {
		t.Errorf("the target of the pruned link: %v", err)
	}
}

func TestLogsPruneNeverFails(t *testing.T) {
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("missing directory", func(t *testing.T) {
		dir := logsDir(t) + "/missing"
		pruneLogs(dir, 1)
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Errorf("Lstat(%s) = %v, want it still missing", dir, err)
		}
	})

	t.Run("directory in place of a file of a set", func(t *testing.T) {
		dir := logsDir(t)
		makeLogSet(t, dir, "1", old)
		makeLogSet(t, dir, "2", old.Add(time.Hour))
		makeLogSet(t, dir, "3", old.Add(2*time.Hour))
		for _, name := range []string{"1.out", "2.out"} {
			if err := os.Remove(dir + "/" + name); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(dir+"/"+name, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		pruneLogs(dir, 1)
		// The empty directories stay, and every other file of both sets goes.
		assertEntries(t, dir, append(setFiles("3"), "1.out", "2.out"))
	})

	t.Run("directory in place of a prompt file", func(t *testing.T) {
		dir := logsDir(t)
		makeLogSet(t, dir, "2", old)
		if err := os.Mkdir(dir+"/1.prompt", 0o700); err != nil {
			t.Fatal(err)
		}
		pruneLogs(dir, 1)
		assertEntries(t, dir, append(setFiles("2"), "1.prompt"))
	})

	t.Run("read-only directory", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root deletes from a read-only directory")
		}
		dir := logsDir(t)
		makeLogSet(t, dir, "1", old)
		makeLogSet(t, dir, "2", old.Add(time.Hour))
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Error(err)
			}
		})
		pruneLogs(dir, 1)
		assertEntries(t, dir, setFiles("1", "2"))
	})
}

func TestLogsInferSeq(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  int64
	}{
		{name: "empty directory", want: 0},
		{name: "highest number", files: []string{"2.prompt", "10.prompt", "9.prompt"}, want: 10},
		{name: "leading zeros are decimal", files: []string{"010.prompt", "9.prompt"}, want: 10},
		{
			name:  "only prompt files with a number count",
			files: []string{"3.prompt", "7.out", "8.err", "9.console", "a.prompt", "-12.prompt", "+13.prompt", ".14.prompt", ".prompt"},
			want:  3,
		},
		// `$((10#99999999999999999999))` in bash.
		{name: "a number too large wraps around", files: []string{"99999999999999999999.prompt"}, want: 7766279631452241919},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := logsDir(t)
			for _, name := range test.files {
				writeFile(t, dir+"/"+name, "")
			}
			if got := inferLogSeq(dir); got != test.want {
				t.Errorf("inferLogSeq() = %d, want %d", got, test.want)
			}
		})
	}

	t.Run("missing directory", func(t *testing.T) {
		if got := inferLogSeq(logsDir(t) + "/missing"); got != 0 {
			t.Errorf("inferLogSeq() = %d, want 0", got)
		}
	})

	t.Run("a prompt file that is not a regular file", func(t *testing.T) {
		dir := logsDir(t)
		writeFile(t, dir+"/1.prompt", "")
		if err := os.Mkdir(dir+"/5.prompt", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dir+"/missing", dir+"/6.prompt"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dir+"/1.prompt", dir+"/4.prompt"); err != nil {
			t.Fatal(err)
		}
		if got := inferLogSeq(dir); got != 4 {
			t.Errorf("inferLogSeq() = %d, want 4", got)
		}
	})
}
