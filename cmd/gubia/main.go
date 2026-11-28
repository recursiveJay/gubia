// Command gubia is the Go engine of the gubia loop. The port is in progress:
// the engine that runs plans is still the bash script at the repo root.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "gubia: the Go engine is not implemented yet")
	os.Exit(1)
}
