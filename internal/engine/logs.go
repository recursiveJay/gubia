package engine

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"syscall"
)

// logSuffixes are the files of the log set of an iteration, `<seq>.<suffix>`.
var logSuffixes = []string{"prompt", "out", "err", "console"}

// inferLogSeq returns the highest sequence number of the log sets under dir, or
// 0 when there is none, as the bash engine's run_infer_log_seq does. The run
// numbers its next set one above it, so that a relaunch does not overwrite the
// logs of the previous one. A number too large for 64 bits wraps around, as in
// the arithmetic of bash.
func inferLogSeq(dir string) int64 {
	var highest int64
	for _, prefix := range logPrefixes(dir) {
		var seq int64
		for _, digit := range []byte(prefix) {
			seq = seq*10 + int64(digit-'0')
		}
		highest = max(highest, seq)
	}
	return highest
}

// logLimit returns how many log sets the value of loop_max_logs keeps, a text
// made of digits, as the arithmetic of the bash engine's run_prune_logs reads
// it: a leading zero makes it octal, and a number too large for 64 bits wraps
// around. ok is false when there is nothing to prune by: a value that is not an
// octal number, such as "08", or one that wraps around to less than 1.
func logLimit(value string) (keep int, ok bool) {
	base := int64(10)
	if strings.HasPrefix(value, "0") {
		base = 8
	}
	var n int64
	for _, digit := range []byte(value) {
		d := int64(digit - '0')
		if d >= base {
			return 0, false
		}
		n = n*base + d
	}
	return int(n), n >= 1
}

// pruneLogs deletes the log sets under dir except the keep (at least 1) most
// recent ones, as the bash engine's run_prune_logs does. A set is as old as the
// modification time of its prompt file, in whole seconds; of two sets of the
// same second, the one whose prefix sorts last as text is the more recent. A
// symlink counts with its own time.
//
// Pruning is maintenance, not a result of the iteration, so it reports nothing:
// what it cannot read or delete stays.
func pruneLogs(dir string, keep int) {
	type logSet struct {
		prefix   string
		modified int64
	}
	var sets []logSet
	for _, prefix := range logPrefixes(dir) {
		info, err := os.Lstat(dir + "/" + prefix + ".prompt")
		if err != nil {
			continue
		}
		sets = append(sets, logSet{prefix: prefix, modified: info.ModTime().Unix()})
	}
	if len(sets) <= keep {
		return
	}
	// Most recent first.
	slices.SortFunc(sets, func(a, b logSet) int {
		return cmp.Or(cmp.Compare(b.modified, a.modified), strings.Compare(b.prefix, a.prefix))
	})
	for _, set := range sets[keep:] {
		for _, suffix := range logSuffixes {
			// Unlink, unlike os.Remove, leaves a directory, as `rm -f` does.
			_ = syscall.Unlink(dir + "/" + set.prefix + "." + suffix)
		}
	}
}

// logPrefixes returns the prefix of each log set under dir: the name, made of
// digits only, of a `<prefix>.prompt` that is a regular file or a symlink to
// one. The prompt file stands for its set because every iteration writes it. A
// directory that cannot be read has no sets.
func logPrefixes(dir string) []string {
	// On an error, the entries read before it still count.
	entries, _ := os.ReadDir(dir)
	var prefixes []string
	for _, entry := range entries {
		prefix, found := strings.CutSuffix(entry.Name(), ".prompt")
		if !found || prefix == "" || strings.Trim(prefix, "0123456789") != "" {
			continue
		}
		if info, err := os.Stat(dir + "/" + entry.Name()); err != nil || !info.Mode().IsRegular() {
			continue
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}
