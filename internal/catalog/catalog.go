// Package catalog resolves and loads `agents.toml`, the agent catalog that
// replaces the bash `agents.sh`, as vault/migration-go/ref/catalog-toml.md
// defines it. The catalog is data: this package has no per-agent code and no
// fixed agent names.
package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// Catalog is the content of `agents.toml`.
type Catalog struct {
	Agents   map[string]Agent `toml:"agents"`
	Models   map[string]Model `toml:"models"`
	Fallback Fallback         `toml:"fallback"`
}

// Agent is an `[agents.<name>]` table: how to invoke one agent CLI.
type Agent struct {
	Argv []string          `toml:"argv"`
	Env  map[string]string `toml:"env"`
	// NoThinking is what the agent adds when thinking is false. It is nil
	// when the agent has no `no_thinking` table.
	NoThinking *NoThinking `toml:"no_thinking"`
	Prompt     string      `toml:"prompt"`
	Output     string      `toml:"output"`
	SkillsDir  string      `toml:"skills_dir"`
}

// NoThinking is the `no_thinking` table of an agent.
type NoThinking struct {
	Argv []string          `toml:"argv"`
	Env  map[string]string `toml:"env"`
}

// Model is an entry of `[models]`: the agent that runs a model and the name
// that agent gives it.
type Model struct {
	Agent string `toml:"agent"`
	Model string `toml:"model"`
}

// Fallback holds the three fallback lists of `[fallback]`. Each item names an
// entry of `[models]`.
type Fallback struct {
	Low    []string `toml:"low"`
	Medium []string `toml:"medium"`
	High   []string `toml:"high"`
}

// Resolve returns the path of the catalog: `GUBIA_AGENTS_TOML` when it is not
// empty, else `config/agents.toml` of the current directory when it is a
// regular file, else `~/.config/gubia/agents.toml`. It does not check that
// the returned path exists; Load does.
func Resolve() string {
	if path := os.Getenv("GUBIA_AGENTS_TOML"); path != "" {
		return path
	}
	local := filepath.Join("config", "agents.toml")
	if info, err := os.Stat(local); err == nil && info.Mode().IsRegular() {
		return local
	}
	// An unset HOME gives "/.config/...", as "$HOME/.config/..." does in bash.
	return os.Getenv("HOME") + "/.config/gubia/agents.toml"
}

// Load reads and decodes the catalog at path. Every error is a missing or
// invalid catalog, and names path.
func Load(path string) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("gubia: cannot read agent catalog: %w", err)
	}
	c, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("gubia: %s: invalid agent catalog: %w", path, err)
	}
	return c, nil
}

// Decode decodes the content of a catalog and checks it. A key that the shape
// of the catalog does not have is an error, also when it differs only in case
// from one that it has. So is a catalog that breaks a load check.
func Decode(data []byte) (*Catalog, error) {
	// The library matches keys to struct fields ignoring case, also in strict
	// mode, and its strict errors drop the parents of a key in an inline
	// table. So the keys are checked first, on a generic decode, which keeps
	// them as written.
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, describe(err)
	}
	if unknown := unknownKeys(nil, raw, catalogKeys); len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown key: %s", strings.Join(unknown, ", "))
	}
	// Strict mode still rejects a key that catalogKeys accepts and no field
	// of the types takes.
	var c Catalog
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&c); err != nil {
		return nil, describe(err)
	}
	if err := check(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// describe adds the line and column to a decoding error of the library.
func describe(err error) error {
	var decode *toml.DecodeError
	if errors.As(err, &decode) {
		row, column := decode.Position()
		return fmt.Errorf("line %d, column %d: %w", row, column, err)
	}
	return err
}

// shape is the set of keys that a table of the catalog accepts, each with the
// shape of its value. A nil shape is a value whose content is not checked: a
// scalar, an array, or a table with free keys such as `env`.
type shape interface {
	// child returns the shape of the value of key, and whether the table
	// accepts that key.
	child(key string) (shape, bool)
}

// fixed is a table with a closed set of keys, written in this exact case.
type fixed map[string]shape

func (f fixed) child(key string) (shape, bool) {
	s, ok := f[key]
	return s, ok
}

// named is a table whose keys are free names, all with values of one shape.
type named struct{ of shape }

func (n named) child(string) (shape, bool) { return n.of, true }

// catalogKeys mirrors the `toml` tags of Catalog and of the types it holds.
var catalogKeys shape = fixed{
	"agents": named{fixed{
		"argv":        nil,
		"env":         nil,
		"no_thinking": fixed{"argv": nil, "env": nil},
		"prompt":      nil,
		"output":      nil,
		"skills_dir":  nil,
	}},
	"models":   named{fixed{"agent": nil, "model": nil}},
	"fallback": fixed{"low": nil, "medium": nil, "high": nil},
}

// unknownKeys returns the dotted path of every key of table that s does not
// accept.
func unknownKeys(path []string, table map[string]any, s shape) []string {
	var unknown []string
	for key, value := range table {
		at := append(slices.Clip(path), key)
		child, ok := s.child(key)
		if !ok {
			unknown = append(unknown, strings.Join(at, "."))
			continue
		}
		if sub, isTable := value.(map[string]any); isTable && child != nil {
			unknown = append(unknown, unknownKeys(at, sub, child)...)
		}
	}
	return unknown
}
