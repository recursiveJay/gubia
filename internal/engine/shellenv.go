package engine

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

// maxShellLevel is the level from which bash starts again at 1.
const maxShellLevel = 1000

// shellEnv returns environ as the bash engine hands it to a command: SHLVL is
// one level deeper, PWD names the working directory, `_` is gone, and so is an
// OLDPWD that is not a directory.
//
// An inherited PWD stays as it is spelled if it is an absolute path to the
// working directory; otherwise PWD is the physical path of that directory.
func shellEnv(environ []string) []string {
	level := "0"
	env := slices.DeleteFunc(slices.Clone(environ), func(pair string) bool {
		name, value, _ := strings.Cut(pair, "=")
		switch name {
		case "SHLVL":
			level = value
			return true
		case "OLDPWD":
			info, err := os.Stat(value)
			return err != nil || !info.IsDir()
		case "_":
			return true
		}
		return false
	})
	env = append(env, "SHLVL="+nextShellLevel(level))
	// Getwd follows the rule of bash for an inherited PWD. It reads that of the
	// engine, which is the one in environ. It fails if the working directory is
	// gone, and then PWD stays.
	if dir, err := os.Getwd(); err == nil {
		// The last pair wins.
		env = append(env, "PWD="+dir)
	}
	return env
}

// nextShellLevel returns the SHLVL of a shell that inherits level. A level that
// is not a number counts as 0.
func nextShellLevel(level string) string {
	n, err := strconv.ParseInt(strings.Trim(level, " \t"), 10, 64)
	if err != nil {
		n = 0
	}
	n++
	switch {
	case n < 0:
		n = 0
	case n >= maxShellLevel:
		n = 1
	}
	return strconv.FormatInt(n, 10)
}
