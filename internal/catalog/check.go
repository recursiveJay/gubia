package catalog

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// The placeholders that an agent can use. The first four are substituted inside
// any value. `{no_thinking}` is only valid as a whole element of `argv`.
const (
	modelPlaceholder         = "{model}"
	effortPlaceholder        = "{effort}"
	promptFilePlaceholder    = "{prompt_file}"
	consoleOutputPlaceholder = "{console_output}"
	noThinkingPlaceholder    = "{no_thinking}"
)

var substituted = []string{
	modelPlaceholder, effortPlaceholder, promptFilePlaceholder, consoleOutputPlaceholder,
}

// placeholder matches a name between braces. Other braces, such as `{}` or a
// JSON object, are literal text.
var placeholder = regexp.MustCompile(`\{[A-Za-z0-9_-]+\}`)

// check applies the load checks that decoding does not cover. raw is the
// generic decode of the same content as c. The error lists every problem.
func check(raw map[string]any, c *Catalog) error {
	var problems []string
	report := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	// An empty file has none of the three.
	for _, table := range []string{"agents", "models", "fallback"} {
		if _, ok := raw[table]; !ok {
			report("missing table [%s]", table)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Agents)) {
		checkAgent("agents."+name, c.Agents[name], report)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Models)) {
		model := c.Models[name]
		if model.Agent == "" {
			report("models.%s.agent is missing or empty", name)
		}
		if model.Model == "" {
			report("models.%s.model is missing or empty", name)
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// checkAgent checks one agent table. at is its dotted path.
func checkAgent(at string, agent Agent, report func(string, ...any)) {
	if len(agent.Argv) == 0 {
		report("%s.argv is missing or empty", at)
	}
	checkMode(at+".prompt", agent.Prompt, "stdin", report)
	checkMode(at+".output", agent.Output, "stdout", report)
	if agent.SkillsDir == "" {
		report("%s.skills_dir is missing or empty", at)
	}

	// always holds the placeholders of every invocation; optional, those
	// that only apply when thinking is false.
	always, optional := map[string]bool{}, map[string]bool{}
	scan := func(found map[string]bool, where, value string) {
		for _, p := range placeholder.FindAllString(value, -1) {
			switch {
			case slices.Contains(substituted, p):
				found[p] = true
			case p == noThinkingPlaceholder:
				report("%s: %s is only valid as a whole element of argv", where, p)
			default:
				report("%s: unknown placeholder %s", where, p)
			}
		}
	}
	scanEnv := func(found map[string]bool, where string, env map[string]string) {
		for _, key := range slices.Sorted(maps.Keys(env)) {
			scan(found, where+"."+key, env[key])
		}
	}
	splices := false
	for _, element := range agent.Argv {
		if element == noThinkingPlaceholder {
			splices = true
			continue
		}
		scan(always, at+".argv", element)
	}
	scanEnv(always, at+".env", agent.Env)

	var noThinkingArgv []string
	if agent.NoThinking != nil {
		noThinkingArgv = agent.NoThinking.Argv
		for _, element := range noThinkingArgv {
			scan(optional, at+".no_thinking.argv", element)
		}
		scanEnv(optional, at+".no_thinking.env", agent.NoThinking.Env)
	}
	// An absent array decodes to nil and `[]` to an empty slice.
	if noThinkingArgv != nil && len(noThinkingArgv) == 0 {
		report("%s.no_thinking.argv is empty", at)
	}
	if splices && noThinkingArgv == nil {
		report("%s.argv has %s, but there is no no_thinking.argv", at, noThinkingPlaceholder)
	}
	if !splices && noThinkingArgv != nil {
		report("%s.no_thinking.argv needs a %s element in argv", at, noThinkingPlaceholder)
	}

	// A file that the agent must use is required in every invocation, so
	// `no_thinking` does not satisfy it. Without the mode it is not valid
	// anywhere.
	checkFile := func(p, key, mode string) {
		switch {
		case mode == "file" && !always[p]:
			report(`%s.%s = "file" needs %s in argv or env`, at, key, p)
		case mode != "file" && (always[p] || optional[p]):
			report(`%s uses %s, which needs %s = "file"`, at, p, key)
		}
	}
	checkFile(promptFilePlaceholder, "prompt", agent.Prompt)
	checkFile(consoleOutputPlaceholder, "output", agent.Output)
}

// checkMode checks `prompt` or `output`: stream, the standard stream of that
// key, or `file`.
func checkMode(at, value, stream string, report func(string, ...any)) {
	switch value {
	case stream, "file":
	case "":
		report("%s is missing or empty", at)
	default:
		report(`%s = %q is not %q or "file"`, at, value, stream)
	}
}
