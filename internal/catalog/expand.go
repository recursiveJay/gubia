package catalog

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Values are the concrete values of one invocation.
type Values struct {
	Model  string
	Effort string
	// Thinking false adds what the `no_thinking` table of the agent holds.
	Thinking bool
	// PromptFile and ConsoleOutput are only used by an agent with the
	// matching file mode: a catalog that passed the load checks has no
	// placeholder for them otherwise.
	PromptFile    string
	ConsoleOutput string
}

// Invocation is an agent table expanded with the values of one invocation.
type Invocation struct {
	// Argv is the whole command line, command included. It runs without a
	// shell.
	Argv []string
	// Env holds the `KEY=VALUE` pairs to add to the inherited environment,
	// sorted by key.
	Env []string
	// Prompt is "stdin" or "file", and Output is "stdout" or "file".
	Prompt string
	Output string
}

// Expand returns the invocation of the agent for v. Placeholders are
// substituted in a single pass, so a value that looks like a placeholder is
// copied literally. An element of argv that is exactly `{no_thinking}` becomes
// the elements of `no_thinking.argv` when thinking is false, and none
// otherwise. A key of `no_thinking.env` wins over the same key of `env`.
//
// The agent must come from a catalog that passed the load checks.
func (a Agent) Expand(v Values) Invocation {
	replacer := strings.NewReplacer(
		modelPlaceholder, v.Model,
		effortPlaceholder, v.Effort,
		promptFilePlaceholder, v.PromptFile,
		consoleOutputPlaceholder, v.ConsoleOutput,
	)
	// The zero value adds nothing, as an agent without the table.
	var noThinking NoThinking
	if !v.Thinking && a.NoThinking != nil {
		noThinking = *a.NoThinking
	}

	invocation := Invocation{Prompt: a.Prompt, Output: a.Output}
	add := func(elements ...string) {
		for _, element := range elements {
			invocation.Argv = append(invocation.Argv, replacer.Replace(element))
		}
	}
	for _, element := range a.Argv {
		if element == noThinkingPlaceholder {
			add(noThinking.Argv...)
			continue
		}
		add(element)
	}

	env := map[string]string{}
	maps.Copy(env, a.Env)
	maps.Copy(env, noThinking.Env)
	for _, key := range slices.Sorted(maps.Keys(env)) {
		invocation.Env = append(invocation.Env, key+"="+replacer.Replace(env[key]))
	}
	return invocation
}

// list returns the fallback list of level, and whether level is one of the
// three levels.
func (f Fallback) list(level string) ([]string, bool) {
	switch level {
	case "low":
		return f.Low, true
	case "medium":
		return f.Medium, true
	case "high":
		return f.High, true
	}
	return nil, false
}

// Entry is an item of a fallback list, resolved to its model and agent.
type Entry struct {
	// Name is the item as the fallback list has it: a key of `[models]`.
	Name  string
	Model Model
	Agent Agent
}

// FallbackEntry resolves the item at index of the fallback list of level. Every
// error is an invalid catalog or an index outside the list: no invocation can be
// built. An index out of range is for the caller to repair before.
func (c *Catalog) FallbackEntry(level string, index int) (Entry, error) {
	list, ok := c.Fallback.list(level)
	if !ok {
		return Entry{}, fmt.Errorf("gubia: run: catalog has no fallback list for level %q", level)
	}
	if index < 0 || index >= len(list) {
		return Entry{}, fmt.Errorf("gubia: run: index %d is outside fallback.%s, which has %d items",
			index, level, len(list))
	}
	name := list[index]
	model, ok := c.Models[name]
	if !ok {
		return Entry{}, fmt.Errorf("gubia: run: model %s from the active fallback list is not defined in [models]", name)
	}
	agent, ok := c.Agents[model.Agent]
	if !ok {
		return Entry{}, fmt.Errorf("gubia: run: model %s requires agent %s, but the catalog does not define it",
			name, model.Agent)
	}
	return Entry{Name: name, Model: model, Agent: agent}, nil
}

// FallbackLen returns the number of items of the fallback list of level. It is
// 0 for an unknown level.
func (c *Catalog) FallbackLen(level string) int {
	list, _ := c.Fallback.list(level)
	return len(list)
}
