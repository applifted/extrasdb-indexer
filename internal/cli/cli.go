package cli

import (
	"context"
	"fmt"
	"io"
)

var Version = "0.1.0-dev"

// Run executes the CLI entrypoint.
func Run(_ context.Context, args []string, stdout, _ io.Writer) error {
	if len(args) > 0 && args[0] == "version" {
		_, err := fmt.Fprintln(stdout, Version)
		return err
	}
	_, err := fmt.Fprintf(stdout, "extrasdb-indexer %s\n", Version)
	return err
}
