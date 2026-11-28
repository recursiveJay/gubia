package plan

import (
	_ "embed"
	"fmt"
	"os"
)

// contractHeader is the fixed text that opens every prompt. It is injected
// verbatim: ${GUBIA_ROOT} and ${GUBIA_PLAN} stay as written, since their values
// reach the agent through its environment.
//
//go:embed contract-header.md
var contractHeader string

// Prompt composes the prompt of one iteration: the contract header followed by
// the whole plan file, byte for byte. The plan is read on each call, and the
// task files that it links to are not opened. It fails when the plan cannot be
// read.
func (p Plan) Prompt() ([]byte, error) {
	content, err := os.ReadFile(p.Path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the plan: %w", err)
	}
	return append([]byte(contractHeader), content...), nil
}
