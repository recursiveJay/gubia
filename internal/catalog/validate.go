package catalog

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// expandHome replaces a leading "~" of path with home. It is how the
// catalog's skills_dir, written against the user's home, is checked for
// existence on the real filesystem.
func expandHome(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return home + path[1:]
	}
	return path
}

// ValidateConfig reports the failures of `gubia config validate` that concern
// the catalog, as the catalog reference defines them: every model points to a
// defined agent, the three fallback lists are non-empty with every item in
// [models], and the gubia/judge skills exist in the skills_dir of each agent
// of the active list, with a leading "~" expanded against home. Every failure
// is accumulated as a full stderr line, in a deterministic order; the result
// is empty when the catalog is valid.
//
// The active list is the fallback list of level, which the caller has already
// constrained to low|medium|high by validating the state. A model in a list
// that is missing, or whose agent is missing, is reported once by the checks
// above and skipped here: its agent cannot be resolved.
func (c *Catalog) ValidateConfig(level, home string) []string {
	var problems []string
	report := func(format string, args ...any) {
		problems = append(problems, "gubia: config validate: "+fmt.Sprintf(format, args...))
	}

	// Every model points to a defined agent.
	for _, name := range slices.Sorted(maps.Keys(c.Models)) {
		model := c.Models[name]
		if _, ok := c.Agents[model.Agent]; !ok {
			report("model %s requires agent %s, but the catalog does not define it", name, model.Agent)
		}
	}

	// The three fallback lists are non-empty and each item is in [models].
	for _, levelName := range []string{"low", "medium", "high"} {
		list, _ := c.Fallback.list(levelName)
		if len(list) == 0 {
			report("fallback.%s is empty", levelName)
			continue
		}
		for _, item := range list {
			if _, ok := c.Models[item]; !ok {
				report("model %s in fallback.%s is not defined in [models]", item, levelName)
			}
		}
	}

	// Skills of the active list only: rotation can reach any of its agents.
	active, _ := c.Fallback.list(level)
	seen := map[string]bool{}
	for _, item := range active {
		model, ok := c.Models[item]
		if !ok {
			continue
		}
		agent, ok := c.Agents[model.Agent]
		if !ok {
			continue
		}
		if seen[model.Agent] {
			continue
		}
		seen[model.Agent] = true
		dir := expandHome(agent.SkillsDir, home)
		for _, skill := range []string{"gubia", "judge"} {
			// Not filepath.Join: it would resolve a ".." of the home by its
			// text, which is wrong after a symbolic link.
			skillPath := dir + "/" + skill + "/SKILL.md"
			if info, err := os.Stat(skillPath); err != nil || !info.Mode().IsRegular() {
				report("skill %s not installed in the harness for %s (expected: %s)",
					skill, model.Agent, skillPath)
			}
		}
	}

	return problems
}
