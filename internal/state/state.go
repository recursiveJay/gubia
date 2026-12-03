// Package state reads, validates and writes `.gubia/state.env`, the 6-key
// local state of a loop, as the bash engine's `state_` functions do.
package state

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Keys is the closed set of the 6 keys read from state.env, in the order
// Defaults writes them.
var Keys = []string{
	"effort_level", "fallback_list", "model_index", "thinking", "memory_max", "loop_max_logs",
}

// DefaultPath is the state of a loop, relative to the project root. It is the
// path of an engine that has no GUBIA_STATE_ENV, and messages spell it as is.
const DefaultPath = ".gubia/state.env"

// State is the 6 keys of state.env, read as plain strings. Validate checks
// their ranges.
type State struct {
	EffortLevel  string
	FallbackList string
	ModelIndex   string
	Thinking     string
	MemoryMax    string
	LoopMaxLogs  string
	// Absent reports, for each key of Keys by its position, that the file has
	// no line for it. Validate tells it apart from a line with an empty value.
	Absent [6]bool
}

// Defaults is the content Ensure writes for a missing state.env, matching the
// bash engine's state_defaults.
func Defaults() string {
	return "effort_level=medium\n" +
		"fallback_list=default\n" +
		"model_index=0\n" +
		"thinking=true\n" +
		"memory_max=8G\n" +
		"loop_max_logs=20\n"
}

// Ensure creates path with the defaults when it does not exist yet. It never
// touches an existing file. Missing directories get mode 0700 and the file mode
// 0600, as under the bash engine's `umask 077`.
func Ensure(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot stat %s: %w", path, err)
	}
	// Not filepath.Dir: it would resolve a ".." by its text, which is wrong
	// after a symbolic link. bash's `dirname --` keeps the text, so the
	// directory is everything up to the last '/'.
	dir := "."
	if slash := strings.LastIndexByte(path, '/'); slash >= 0 {
		dir = path[:slash+1]
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}
	if err := os.WriteFile(path, []byte(Defaults()), 0o600); err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	return nil
}

// stripQuotes removes a complete pair of single or double quotes from value,
// matching the bash engine's state_strip_quotes. A lone quote character is
// left as-is.
func stripQuotes(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		return value[1 : len(value)-1]
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	return value
}

// Read reads path line by line and returns the 6 keys of the closed set, as
// the bash engine's state_read does: never evaluated, any other key (junk,
// typos, comments) is silently discarded, the first "=" of a line splits key
// from value, a complete pair of quotes around the value is stripped, and the
// last duplicate of a key wins. An unterminated last line is still read.
func Read(path string) (State, error) {
	values, err := readValues(path)
	if err != nil {
		return State{}, err
	}
	s := State{
		EffortLevel:  values["effort_level"],
		FallbackList: values["fallback_list"],
		ModelIndex:   values["model_index"],
		Thinking:     values["thinking"],
		MemoryMax:    values["memory_max"],
		LoopMaxLogs:  values["loop_max_logs"],
	}
	for i, key := range Keys {
		_, present := values[key]
		s.Absent[i] = !present
	}
	return s, nil
}

// readValues returns the keys of the closed set that path has, each with its
// value as Read describes it. A key that the file does not have is absent from
// the map, unlike one with an empty value.
func readValues(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	values := map[string]string{}
	for _, line := range splitLines(string(data)) {
		key, value, found := strings.Cut(line, "=")
		if found && slices.Contains(Keys, key) {
			values[key] = stripQuotes(value)
		}
	}
	return values, nil
}

// ValidationError reports a corrupt state.env: bash's abortive
// state_die/state_validate path, always exit 2 for the caller.
type ValidationError struct {
	msg string
}

func (e *ValidationError) Error() string { return e.msg }

func dieMissing(path, key string) error {
	return &ValidationError{msg: fmt.Sprintf(
		"gubia: %s: missing key: %s (corrupt file)", path, key,
	)}
}

func die(path, key, value, expected string) error {
	return &ValidationError{msg: fmt.Sprintf(
		"gubia: %s: invalid value for %s: %s (expected: %s)", path, key, value, expected,
	)}
}

// Validate checks the ranges of the 6 keys as the bash engine's
// state_validate does, abortively (the caller maps the returned error to
// exit 2, naming the key and value). It never self-heals to the default:
// that would hide the corruption and leave the loop running with an effort
// level different from the one the plan requested.
//
// Two fixes over the bash engine (vault/migration-go/ref/parity.md):
//   - `state_read` starts every value empty on each re-read (Read already
//     does this: a key absent from the file reads as ""), and any of the
//     six keys being absent is invalid here, named in Keys order. The bash
//     engine only validates presence implicitly through the 3 keys it
//     range-checks, silently keeping a stale value for the other 3. A line
//     with an empty value is not an absent key: only a range check rejects
//     it.
//   - `loop_max_logs` must be an integer >= 1: the bash engine never
//     validates it in this abortive path, so a non-numeric value crashes
//     the log pruner with exit 1 and "0" deletes every log instead of being
//     rejected. A number too large for 64 bits wraps around, as in bash, and
//     counts as what is left.
func Validate(path string, s State) error {
	for i, key := range Keys {
		if s.Absent[i] {
			return dieMissing(path, key)
		}
	}
	if err := ValidateStartup(path, s); err != nil {
		return err
	}
	if err := checkValue(path, "fallback_list", s.FallbackList); err != nil {
		return err
	}
	return checkValue(path, "loop_max_logs", s.LoopMaxLogs)
}

// ValidateStartup checks only what the bash engine's state_validate does: the
// ranges of effort_level, thinking and model_index, where an absent key is an
// empty value out of range. It is the startup check of `config validate`, whose
// report (ConfigProblems) covers the other keys; every other command needs
// Validate.
func ValidateStartup(path string, s State) error {
	for _, kv := range [][2]string{
		{"effort_level", s.EffortLevel}, {"thinking", s.Thinking}, {"model_index", s.ModelIndex},
	} {
		if err := checkValue(path, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// checkValue returns the ValidationError of a value out of the domain of key.
func checkValue(path, key, value string) error {
	if expected, ok := inDomain(key, value); !ok {
		return die(path, key, value, expected)
	}
	return nil
}

// inDomain reports whether value is in the domain of key, one of effort_level,
// fallback_list, thinking, model_index and loop_max_logs, and describes that
// domain.
func inDomain(key, value string) (expected string, ok bool) {
	switch key {
	case "effort_level":
		return "low|medium|high", value == "low" || value == "medium" || value == "high"
	case "fallback_list":
		return "default", value == "default"
	case "thinking":
		return "true|false", value == "true" || value == "false"
	case "model_index":
		return "integer >= 0", isNonNegativeInt(value)
	case "loop_max_logs":
		return "integer >= 1", isNonNegativeInt(value) && WrappedDecimal(value) >= 1
	}
	panic("state: no domain for key " + key)
}

// isNonNegativeInt reports whether value is composed only of digits, the
// same class bash's `*[!0-9]*` glob rejects (no sign, no leading/trailing
// whitespace, not empty).
func isNonNegativeInt(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// WrappedDecimal reads digits, a text made of digits, as a decimal number: a
// leading zero changes nothing ("010" is 10), and one too large for 64 bits
// wraps around, as in the bash engine's arithmetic.
func WrappedDecimal(digits string) int64 {
	var n int64
	for _, digit := range []byte(digits) {
		n = n*10 + int64(digit-'0')
	}
	return n
}

// ReplaceError reports a state.env that cannot be replaced by its new content,
// where the `sed -i` of the bash engine fails: exit 4 for the caller.
type ReplaceError struct {
	path string
	err  error
}

func (e *ReplaceError) Error() string {
	return fmt.Sprintf("cannot write %s: %v", e.path, e.err)
}

// Unwrap returns the cause.
func (e *ReplaceError) Unwrap() error { return e.err }

// Write performs the surgical single-key write of the bash engine's
// state_set: every line starting with "key=" is replaced with "key=value",
// every other byte of the file (comments, other keys, a missing final
// newline) is left untouched. It errors, naming the missing key, when no
// line of the file starts with "key=" — the same corrupt-file class as
// Validate, mapped by the caller to exit 2. A file that cannot be read is the
// same error: no line of it is found, as by the `grep` of the bash engine.
//
// As `sed -i`, it does not write into the file: it puts a new one, with the
// same permissions, in its place. A read-only file is replaced all the same, a
// symlink becomes a regular file and its target keeps the old content, and a
// reader never sees the file half written. A directory that does not take the
// new file is a *ReplaceError.
func Write(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return dieMissing(path, key)
	}
	pattern := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `=.*`)
	if !pattern.Match(data) {
		return dieMissing(path, key)
	}
	replaced := pattern.ReplaceAll(data, []byte(key+"="+value))
	if err := replaceFile(path, replaced); err != nil {
		// The cause without the name of the temporary file.
		var onPath *fs.PathError
		var onLink *os.LinkError
		switch {
		case errors.As(err, &onPath):
			err = onPath.Err
		case errors.As(err, &onLink):
			err = onLink.Err
		}
		return &ReplaceError{path: path, err: err}
	}
	return nil
}

// replaceFile renames over path a new file of its directory that holds data and
// has the permissions of the file that path leads to.
func replaceFile(path string, data []byte) (err error) {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	// Not filepath.Dir: it would resolve a ".." by its text, which is wrong
	// after a symbolic link.
	dir := "."
	if slash := strings.LastIndexByte(path, '/'); slash >= 0 {
		dir = path[:slash+1]
	}
	file, err := os.CreateTemp(dir, "state.env.*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			// The error that is returned is the one that matters.
			_ = os.Remove(file.Name())
		}
	}()
	_, err = file.Write(data)
	if err == nil {
		err = file.Chmod(info.Mode().Perm())
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// RotateModelIndex performs the circular rotation of model_index within the
// active level's fallback list (vault/spec/engine.md, "Model rotation"),
// matching the bash engine's state_rotate_model_index: the next index wraps
// back to 0 past the last model, and a degenerate list (length <= 0) also
// resets to 0 without rotating, with a warning written to warn instead of
// aborting. Persists the new index with Write in addition to returning it.
func RotateModelIndex(path string, modelIndex, activeLen int, warn io.Writer) (int, error) {
	var next int
	if activeLen <= 0 {
		if warn != nil {
			fmt.Fprintf(warn, "gubia: %s: empty active list (length %d); model_index set to 0 without rotating\n",
				path, activeLen)
		}
		next = 0
	} else {
		next = (modelIndex + 1) % activeLen
	}
	if err := Write(path, "model_index", strconv.Itoa(next)); err != nil {
		return 0, err
	}
	return next, nil
}

// splitLines splits data on "\n" the way bash's `read -r` loop does: a
// trailing newline does not produce a final empty line, but an unterminated
// last line is still returned.
func splitLines(data string) []string {
	if data == "" {
		return nil
	}
	lines := strings.Split(data, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
