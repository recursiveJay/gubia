// Package plan resolves the plan of a loop and the files anchored to it.
package plan

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Plan is a plan path resolved once, at the start of a run. Build it with
// Resolve: later changes of the working directory do not move it.
type Plan struct {
	// Root is the physical path of the directory of the launch, the value of
	// GUBIA_ROOT.
	Root string
	// Path is the physical directory of the plan plus its base name as given.
	// It is always under Root.
	Path string
}

// Resolve resolves path against the working directory, which is the project
// root, and fails when the plan does not fall under it. Only the directory of
// the plan has to exist and only its symlinks are followed: the plan file is
// not read.
func Resolve(path string) (Plan, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Plan{}, fmt.Errorf("cannot resolve the project root: %w", err)
	}
	root, err := physicalDir(cwd)
	if err != nil {
		return Plan{}, fmt.Errorf("cannot resolve the project root: %w", err)
	}
	dir, err := changedDir(cwd, root, dirName(path))
	if err != nil {
		return Plan{}, fmt.Errorf("cannot resolve plan path: %s", path)
	}
	// Plain concatenation: filepath.Join would clean away a base name that is
	// "." or "..".
	resolved := dir + "/" + baseName(path)
	if !strings.HasPrefix(resolved, root+"/") {
		return Plan{}, fmt.Errorf("the plan (%s) does not fall under the project root (%s)", resolved, root)
	}
	return Plan{Root: root, Path: resolved}, nil
}

// Rel is the plan path relative to the root, the value of GUBIA_PLAN.
func (p Plan) Rel() string {
	return strings.TrimPrefix(p.Path, p.Root+"/")
}

// StopFile is the path of the stop file of this plan, next to the plan.
func (p Plan) StopFile() string {
	return dirName(p.Path) + "/stop.md"
}

// StopRequested reports whether the stop file exists as a regular file, or as a
// link to one.
func (p Plan) StopRequested() bool {
	info, err := os.Stat(p.StopFile())
	return err == nil && info.Mode().IsRegular()
}

// changedDir returns the physical path of the directory that `cd dir` reaches
// in bash from the working directory cwd, whose physical path is root. A ".."
// first removes the previous component of the path as written, even when that
// component is a symlink. The path as the system reads it is the fallback.
func changedDir(cwd, root, dir string) (string, error) {
	// POSIX lets exactly two leading slashes mean something else, so bash keeps
	// them in `pwd -P`: such a path is only under the root "/".
	prefix := ""
	if strings.HasPrefix(dir, "//") && !strings.HasPrefix(dir, "///") {
		prefix = "/"
	}
	if logical, ok := logicalPath(cwd, dir); ok {
		if physical, err := physicalDir(logical); err == nil {
			return prefix + physical, nil
		}
	}
	if !filepath.IsAbs(dir) {
		dir = root + "/" + dir
	}
	physical, err := physicalDir(dir)
	if err != nil {
		return "", err
	}
	return prefix + physical, nil
}

// logicalPath makes dir absolute against cwd and removes its "." and ".."
// components textually. It fails when a ".." follows something that is not a
// directory.
func logicalPath(cwd, dir string) (string, bool) {
	if !filepath.IsAbs(dir) {
		dir = cwd + "/" + dir
	}
	var kept []string
	for _, name := range strings.Split(dir, "/") {
		switch name {
		case "", ".":
		case "..":
			if len(kept) == 0 {
				continue
			}
			info, err := os.Stat("/" + strings.Join(kept, "/"))
			if err != nil || !info.IsDir() {
				return "", false
			}
			kept = kept[:len(kept)-1]
		default:
			kept = append(kept, name)
		}
	}
	return "/" + strings.Join(kept, "/"), true
}

// physicalDir follows every symlink of the absolute path dir and checks that
// the result is a directory that can be entered.
func physicalDir(dir string) (string, error) {
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	// The "/." fails on a file and on a directory without search permission.
	if _, err := os.Stat(physical + "/."); err != nil {
		return "", err
	}
	return physical, nil
}

// dirName is dirname(1). Unlike filepath.Dir, it ignores trailing slashes and
// leaves ".." and symlinks for the resolution to read.
func dirName(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" && path != "" {
		return "/"
	}
	slash := strings.LastIndexByte(trimmed, '/')
	if slash < 0 {
		return "."
	}
	if dir := strings.TrimRight(trimmed[:slash], "/"); dir != "" {
		return dir
	}
	return "/"
}

// baseName is basename(1). Unlike filepath.Base, it returns "" for "".
func baseName(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" && path != "" {
		return "/"
	}
	return trimmed[strings.LastIndexByte(trimmed, '/')+1:]
}
