package state

import (
	"fmt"
	"os"
	"strings"
)

// ConfigProblems reports the failures of `gubia config validate` that concern
// the state at path, as the bash engine's config_validate_scalars does: the six
// keys present, each with a value in its domain. Every failure is accumulated as
// a full stderr line, the missing keys first and then the values, both in Keys
// order; the result is empty when the state is valid.
//
// It is stricter than Validate on two keys that a run does not check:
// fallback_list has to be "default", the only set of lists that a catalog has,
// and memory_max has to be a value of systemd's MemoryMax=, which an empty one
// is not.
func ConfigProblems(path string) []string {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return []string{"gubia: config validate: local state not found: " + path}
	}
	values, err := readValues(path)
	if err != nil {
		return []string{"gubia: config validate: " + err.Error()}
	}

	var problems, missing []string
	for _, key := range Keys {
		if _, ok := values[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		problems = append(problems, fmt.Sprintf("gubia: config validate: %s: missing keys: %s (corrupt file)",
			path, strings.Join(missing, " ")))
	}
	// A missing key is reported once, not also as an invalid empty value.
	for _, key := range Keys {
		value, present := values[key]
		if !present {
			continue
		}
		var expected string
		var ok bool
		switch key {
		case "fallback_list":
			expected, ok = "default", value == "default"
		case "memory_max":
			expected = "integer with optional K|M|G|T suffix, percentage, or infinity"
			ok = isMemoryMax(value)
		default:
			expected, ok = inDomain(key, value)
		}
		if !ok {
			problems = append(problems, fmt.Sprintf("gubia: config validate: %s: invalid value for %s: %s (expected: %s)",
				path, key, value, expected))
		}
	}
	return problems
}

// isMemoryMax reports whether value is "infinity", or an integer with at most
// one of the suffixes K, M, G, T and %.
func isMemoryMax(value string) bool {
	if value == "infinity" {
		return true
	}
	if value != "" && strings.IndexByte("KMGT%", value[len(value)-1]) >= 0 {
		value = value[:len(value)-1]
	}
	return isNonNegativeInt(value)
}
